package sports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"pushups-bot/internal/economy"
	"pushups-bot/internal/shared"
	"pushups-bot/internal/store"
)

const (
	gammaURL = "https://gamma-api.polymarket.com"
	dataURL  = "https://data-api.polymarket.com"
	margin   = 0.95
	minCents = 101
	maxEvents = 20
	cacheFor  = 45 * time.Second
	stakeMin  = 10
	stakeMax  = 1000
)

var (
	ErrStake = errors.New("неверная ставка")
	ErrGone  = errors.New("Матч уже недоступен")
	ErrOnce  = errors.New("Ты уже поставил на этот матч")
	ErrOwner = errors.New("Эта ставка уже занята")
	ErrLine  = errors.New("Линия ставок сейчас недоступна")
	ErrMoved = errors.New("Кэф изменился, открой матч ещё раз")

	errConflict = errors.New("conflict")
	errSettled  = errors.New("settled")
	errBadID    = errors.New("Неверный id ставки")

	httpClient = shared.NewHTTPClient()
	wanted     = map[string]bool{"epl": true, "ucl": true, "cs2": true, "dota2": true, "nba": true, "lol": true}
)

type Outcome struct {
	Label       string  `json:"label"`
	Odds        float64 `json:"odds"`
	ConditionID string  `json:"conditionId"`
	index       int
	cents       int
	token       string
}

type Event struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Sport    string    `json:"sport"`
	Start    time.Time `json:"start"`
	Outcomes []Outcome `json:"outcomes"`
	slug     string
	game     string
}

type Bet struct {
	EventID string  `json:"eventId"`
	Title   string  `json:"title"`
	Outcome string  `json:"outcome"`
	Stake   int     `json:"stake"`
	Odds    float64 `json:"odds"`
	Payout  int     `json:"payout"`
	Status  string  `json:"status"`
}

type rawEvent struct {
	ID        string      `json:"id"`
	Title     string      `json:"title"`
	StartTime string      `json:"startTime"`
	Closed    bool        `json:"closed"`
	Markets   []rawMarket     `json:"markets"`
	Slug      string          `json:"slug"`
	GameID    json.RawMessage `json:"gameId"`
	sport     string
}

type rawMarket struct {
	ConditionID      string `json:"conditionId"`
	SportsMarketType string `json:"sportsMarketType"`
	Question         string `json:"question"`
	Outcomes         string `json:"outcomes"`
	OutcomePrices    string `json:"outcomePrices"`
	GameStartTime    string `json:"gameStartTime"`
	Closed           bool   `json:"closed"`
	ClobTokenIDs     string `json:"clobTokenIds"`
}

type resolution struct {
	ConditionID string          `json:"condition_id"`
	Status      string          `json:"status"`
	Payouts     []float64       `json:"payouts"`
	Price       json.RawMessage `json:"price"`
}

var (
	boardMu     sync.Mutex
	boardAt     time.Time
	boardEvents []Event

	seriesMu   sync.Mutex
	seriesAt   time.Time
	seriesList []league
)

type league struct {
	id    int
	sport string
}

func SettleLoop() {
	go marketLoop()
	go sportsLoop()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		func() {
			defer shared.Protect("расчёт ставок на спорт")
			settle()
		}()
		<-ticker.C
	}
}

func List() ([]Event, error) {
	boardMu.Lock()
	cached := boardEvents
	fresh := cached != nil && time.Since(boardAt) < cacheFor
	boardMu.Unlock()
	if fresh {
		return applyLive(cached), nil
	}
	events, err := load(time.Now())
	if err != nil {
		if cached != nil {
			return applyLive(cached), nil
		}
		return nil, err
	}
	publishTokens(events)
	boardMu.Lock()
	boardEvents = events
	boardAt = time.Now()
	boardMu.Unlock()
	return applyLive(events), nil
}

func Mine(guildID, userID int64) ([]Bet, error) {
	ctx, cancel := store.Ctx()
	defer cancel()
	rows, err := store.DB.Query(ctx, `SELECT event_id, event_title, outcome, stake, odds_cents, payout, status
		FROM sport_bets WHERE guild_id = $1 AND user_id = $2 ORDER BY created_at DESC LIMIT 30`, guildID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bet{}
	for rows.Next() {
		var b Bet
		var cents int
		if err := rows.Scan(&b.EventID, &b.Title, &b.Outcome, &b.Stake, &cents, &b.Payout, &b.Status); err != nil {
			return nil, err
		}
		b.Odds = float64(cents) / 100
		out = append(out, b)
	}
	return out, rows.Err()
}

type stakeError int

func (min stakeError) Error() string {
	return fmt.Sprintf("Ставка — от %d до %d поинтов", int(min), stakeMax)
}

func (stakeError) Is(target error) bool {
	return target == ErrStake
}

func stakeAllowed(stake, min int) error {
	if min < 1 || min > stakeMax {
		min = stakeMin
	}
	if stake < min || stake > stakeMax {
		return stakeError(min)
	}
	return nil
}

func Place(guildID, userID int64, id, eventID, conditionID, outcome string, stake, minStake int, seenOdds float64) (Bet, int, error) {
	if id == "" || len(id) > 64 {
		return Bet{}, 0, errBadID
	}
	if err := stakeAllowed(stake, minStake); err != nil {
		return Bet{}, 0, err
	}
	events, err := List()
	if err != nil {
		return Bet{}, 0, ErrLine
	}
	ev, offer, ok := find(events, eventID, conditionID, outcome)
	if !ok || !ev.Start.After(time.Now()) {
		return Bet{}, 0, ErrGone
	}
	if !sameOdds(seenOdds, offer.cents) {
		return Bet{}, 0, ErrMoved
	}
	bet := Bet{EventID: ev.ID, Title: ev.Title, Outcome: offer.Label, Stake: stake, Odds: offer.Odds, Status: "open"}
	bal, err := economy.ApplyInsert(guildID, userID, economy.Insert{
		SQL: `INSERT INTO sport_bets (id, guild_id, user_id, event_id, condition_id, event_title, outcome, outcome_index, stake, odds_cents)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT DO NOTHING`,
		Args:     []any{id, guildID, userID, ev.ID, offer.ConditionID, ev.Title, offer.Label, offer.index, stake, offer.cents},
		Conflict: errConflict,
	}, economy.Move{Amount: -stake, Ref: "sport:stake:" + id, Reason: "ставка на спорт"})
	if errors.Is(err, errConflict) {
		return booked(id, guildID, userID, ev.ID)
	}
	if err != nil {
		return Bet{}, 0, err
	}
	return bet, bal, nil
}

func booked(id string, guildID, userID int64, eventID string) (Bet, int, error) {
	ctx, cancel := store.Ctx()
	defer cancel()
	var b Bet
	var cents, ownerGuild int64
	var owner int64
	err := store.DB.QueryRow(ctx, `SELECT guild_id, user_id, event_id, event_title, outcome, stake, odds_cents, payout, status
		FROM sport_bets WHERE id = $1`, id).Scan(&ownerGuild, &owner, &b.EventID, &b.Title, &b.Outcome, &b.Stake, &cents, &b.Payout, &b.Status)
	if err == nil {
		if owner != userID || ownerGuild != guildID {
			return Bet{}, 0, ErrOwner
		}
		b.Odds = float64(cents) / 100
		bal, balErr := economy.Balance(guildID, userID)
		return b, bal, balErr
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Bet{}, 0, err
	}
	var one int
	err = store.DB.QueryRow(ctx, `SELECT 1 FROM sport_bets WHERE guild_id = $1 AND user_id = $2 AND event_id = $3`, guildID, userID, eventID).Scan(&one)
	if err == nil {
		return Bet{}, 0, ErrOnce
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Bet{}, 0, ErrGone
	}
	return Bet{}, 0, err
}

func find(events []Event, eventID, conditionID, label string) (Event, Outcome, bool) {
	for _, ev := range events {
		if ev.ID != eventID {
			continue
		}
		for _, o := range ev.Outcomes {
			if o.ConditionID == conditionID && o.Label == label {
				return ev, o, true
			}
		}
	}
	return Event{}, Outcome{}, false
}

func load(now time.Time) ([]Event, error) {
	leagues, err := series()
	if err != nil {
		return nil, err
	}
	var events []rawEvent
	var failed error
	ok := 0
	for _, item := range leagues {
		var page struct {
			Events []rawEvent `json:"events"`
		}
		q := url.Values{}
		q.Set("series_id", strconv.Itoa(item.id))
		q.Set("closed", "false")
		q.Set("start_time_min", now.UTC().Format(time.RFC3339))
		q.Set("order", "startTime")
		q.Set("ascending", "true")
		q.Set("limit", strconv.Itoa(maxEvents))
		if err := getJSON(gammaURL+"/events/keyset?"+q.Encode(), &page); err != nil {
			failed = err
			continue
		}
		ok++
		for i := range page.Events {
			page.Events[i].sport = item.sport
		}
		events = append(events, page.Events...)
	}
	if ok == 0 {
		return nil, failed
	}
	return collect(now, events), nil
}

func series() ([]league, error) {
	seriesMu.Lock()
	defer seriesMu.Unlock()
	if len(seriesList) > 0 && time.Since(seriesAt) < 6*time.Hour {
		return seriesList, nil
	}
	var rows []struct {
		Sport  string `json:"sport"`
		Series string `json:"series"`
	}
	if err := getJSON(gammaURL+"/sports", &rows); err != nil {
		if len(seriesList) > 0 {
			return seriesList, nil
		}
		return nil, err
	}
	var list []league
	seen := map[int]bool{}
	for _, row := range rows {
		n, err := strconv.Atoi(row.Series)
		if err != nil || n == 0 || !wanted[row.Sport] || seen[n] {
			continue
		}
		seen[n] = true
		list = append(list, league{id: n, sport: row.Sport})
	}
	if len(list) == 0 {
		if len(seriesList) > 0 {
			return seriesList, nil
		}
		return nil, ErrLine
	}
	seriesList = list
	seriesAt = time.Now()
	return list, nil
}

func collect(now time.Time, events []rawEvent) []Event {
	out := []Event{}
	seen := map[string]bool{}
	for _, ev := range events {
		if ev.Closed || ev.ID == "" || seen[ev.ID] {
			continue
		}
		start, ok := parseWhen(ev.StartTime)
		if !ok {
			for _, m := range ev.Markets {
				if start, ok = parseWhen(m.GameStartTime); ok {
					break
				}
			}
		}
		if !ok || !start.After(now) {
			continue
		}
		var offers []Outcome
		for _, m := range ev.Markets {
			offers = append(offers, m.offers()...)
		}
		if len(offers) == 0 {
			continue
		}
		seen[ev.ID] = true
		out = append(out, Event{ID: ev.ID, Title: ev.Title, Sport: ev.sport, Start: start, Outcomes: offers, slug: ev.Slug, game: rawID(ev.GameID)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Start.Equal(out[j].Start) {
			return out[i].Title < out[j].Title
		}
		return out[i].Start.Before(out[j].Start)
	})
	if len(out) > maxEvents {
		out = out[:maxEvents]
	}
	return out
}

func (m rawMarket) offers() []Outcome {
	if m.Closed || m.SportsMarketType != "moneyline" || m.ConditionID == "" {
		return nil
	}
	names := parseStrings(m.Outcomes)
	prices := parsePrices(m.OutcomePrices)
	if len(names) == 0 || len(names) != len(prices) {
		return nil
	}
	if strings.EqualFold(names[0], "yes") {
		cents, ok := haircut(prices[0])
		if !ok {
			return nil
		}
		return []Outcome{{
			Label: yesLabel(m.Question), Odds: float64(cents) / 100,
			ConditionID: m.ConditionID, index: 0, cents: cents, token: tokenAt(m.ClobTokenIDs, 0),
		}}
	}
	var out []Outcome
	for i, name := range names {
		cents, ok := haircut(prices[i])
		if !ok || strings.TrimSpace(name) == "" {
			continue
		}
		out = append(out, Outcome{
			Label: name, Odds: float64(cents) / 100,
			ConditionID: m.ConditionID, index: i, cents: cents, token: tokenAt(m.ClobTokenIDs, i),
		})
	}
	return out
}

func yesLabel(question string) string {
	if strings.Contains(strings.ToLower(question), "draw") {
		return "Ничья"
	}
	rest := strings.TrimPrefix(strings.TrimSpace(question), "Will ")
	if i := strings.Index(rest, " win"); i > 0 {
		return strings.TrimSpace(rest[:i])
	}
	return strings.TrimSpace(question)
}

func haircut(price float64) (int, bool) {
	if price <= 0 || price >= 1 || math.IsNaN(price) {
		return 0, false
	}
	cents := int(math.Round(margin / price * 100))
	if cents < minCents {
		return 0, false
	}
	return cents, true
}

func payout(stake, cents int) int {
	return int(math.Round(float64(stake) * float64(cents) / 100))
}

func parseWhen(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05-07", "2006-01-02 15:04:05-07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func parseStrings(raw string) []string {
	var out []string
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

func parsePrices(raw string) []float64 {
	parts := parseStrings(raw)
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

type openBet struct {
	id, cond       string
	guildID, userID int64
	index, stake, cents int
}

func settle() {
	bets, err := openBets()
	if err != nil {
		log.Printf("Спорт: не прочитал открытые ставки: %v", err)
		return
	}
	if len(bets) == 0 {
		return
	}
	ids := make([]string, 0, len(bets))
	seen := map[string]bool{}
	for _, b := range bets {
		if !seen[b.cond] {
			seen[b.cond] = true
			ids = append(ids, b.cond)
		}
	}
	resolved := map[string]resolution{}
	for i := 0; i < len(ids); i += 20 {
		end := i + 20
		if end > len(ids) {
			end = len(ids)
		}
		part, err := resolutions(ids[i:end])
		if err != nil {
			log.Printf("Спорт: резолюция: %v", err)
			continue
		}
		for k, v := range part {
			resolved[k] = v
		}
	}
	done := 0
	for _, b := range bets {
		res, ok := resolved[strings.ToLower(b.cond)]
		if !ok {
			continue
		}
		switch verdict(res, b.index) {
		case won:
			if err := pay(b, "won", payout(b.stake, b.cents), "sport:win:"+b.id, "выигрыш ставки на спорт"); err != nil {
				log.Printf("Спорт: выплата %s: %v", b.id, err)
				continue
			}
			done++
		case lost:
			if err := markLost(b); err != nil {
				log.Printf("Спорт: проигрыш %s: %v", b.id, err)
				continue
			}
			done++
		case voided:
			if err := pay(b, "void", 0, "sport:void:"+b.id, "возврат ставки на спорт"); err != nil {
				log.Printf("Спорт: возврат %s: %v", b.id, err)
				continue
			}
			done++
		}
	}
	if done > 0 {
		log.Printf("Спорт: рассчитано %d", done)
	}
}

type result int

const (
	wait result = iota
	won
	lost
	voided
)

func verdict(res resolution, index int) result {
	if !strings.EqualFold(res.Status, "resolved") {
		return wait
	}
	if len(res.Payouts) > 0 {
		return payoutVerdict(res.Payouts, index)
	}
	switch priceText(res.Price) {
	case "":
		return wait
	case "1000000000000000000":
		return side(index, 0)
	case "0":
		return side(index, 1)
	default:
		return voided
	}
}

func payoutVerdict(payouts []float64, index int) result {
	if index < 0 || index >= len(payouts) {
		return voided
	}
	best := payouts[0]
	count := 1
	for _, p := range payouts[1:] {
		if p > best {
			best = p
			count = 1
		} else if p == best {
			count++
		}
	}
	if best <= 0 || count != 1 {
		return voided
	}
	if payouts[index] == best {
		return won
	}
	return lost
}

func side(index, winner int) result {
	if index == winner {
		return won
	}
	if index == 0 || index == 1 {
		return lost
	}
	return voided
}

func priceText(raw json.RawMessage) string {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "" || s == "null" || s == "69" {
		return ""
	}
	return s
}

func pay(b openBet, status string, amount int, ref, reason string) error {
	move := economy.Move{Amount: amount, Ref: ref, Reason: reason}
	if status == "void" {
		move.Amount = b.stake
	}
	_, err := economy.ApplyInsert(b.guildID, b.userID, economy.Insert{
		SQL:      `UPDATE sport_bets SET status = $2, payout = $3, settled_at = now() WHERE id = $1 AND status = 'open'`,
		Args:     []any{b.id, status, amount},
		Conflict: errSettled,
	}, move)
	if errors.Is(err, errSettled) {
		return nil
	}
	return err
}

func markLost(b openBet) error {
	_, err := economy.Apply(b.guildID, b.userID, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sport_bets SET status = 'lost', settled_at = now() WHERE id = $1 AND status = 'open'`, b.id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errSettled
		}
		return nil
	})
	if errors.Is(err, errSettled) {
		return nil
	}
	return err
}

func openBets() ([]openBet, error) {
	ctx, cancel := store.Ctx()
	defer cancel()
	rows, err := store.DB.Query(ctx, `SELECT id, guild_id, user_id, condition_id, outcome_index, stake, odds_cents
		FROM sport_bets WHERE status = 'open'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []openBet
	for rows.Next() {
		var b openBet
		if err := rows.Scan(&b.id, &b.guildID, &b.userID, &b.cond, &b.index, &b.stake, &b.cents); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func resolutions(ids []string) (map[string]resolution, error) {
	q := url.Values{}
	q.Set("condition", strings.Join(ids, ","))
	var page struct {
		Data []resolution `json:"data"`
	}
	if err := getJSON(dataURL+"/v2/resolutions?"+q.Encode(), &page); err != nil {
		return nil, err
	}
	out := map[string]resolution{}
	for _, row := range page.Data {
		if row.ConditionID != "" {
			out[strings.ToLower(row.ConditionID)] = row
		}
	}
	return out, nil
}

func getJSON(rawURL string, dest any) error {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pushups-bot")
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("polymarket %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(dest)
}
