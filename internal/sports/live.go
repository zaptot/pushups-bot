package sports

import (
	"bytes"
	"encoding/json"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"pushups-bot/internal/shared"
)

const (
	marketURL = "wss://ws-subscriptions-clob.polymarket.com/ws/market"
	sportsURL = "wss://sports-api.polymarket.com/ws"
)

var (
	feedMu     sync.Mutex
	writeMu    sync.Mutex
	prices     = map[string]float64{}
	deadGames  = map[string]bool{}
	watched    []string
	marketConn *websocket.Conn

	wsDialer = websocket.Dialer{HandshakeTimeout: 10 * time.Second}
)

func marketLoop() {
	for {
		func() {
			defer shared.Protect("сокете цен")
			conn, _, err := wsDialer.Dial(marketURL, nil)
			if err != nil {
				log.Printf("Спорт: сокет цен: %v", err)
				time.Sleep(3 * time.Second)
				return
			}
			defer conn.Close()
			feedMu.Lock()
			marketConn = conn
			ids := append([]string(nil), watched...)
			feedMu.Unlock()
			if len(ids) > 0 {
				_ = writeWS(conn, subMsg(ids))
			}
			readPrices(conn)
			feedMu.Lock()
			if marketConn == conn {
				marketConn = nil
			}
			feedMu.Unlock()
		}()
		time.Sleep(time.Second)
	}
}

func sportsLoop() {
	for {
		func() {
			defer shared.Protect("сокете матчей")
			conn, _, err := wsDialer.Dial(sportsURL, nil)
			if err != nil {
				log.Printf("Спорт: сокет матчей: %v", err)
				time.Sleep(3 * time.Second)
				return
			}
			defer conn.Close()
			for {
				_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
				_, msg, err := conn.ReadMessage()
				if err != nil {
					log.Printf("Спорт: сокет матчей закрылся: %v", err)
					return
				}
				if bytes.Equal(bytes.TrimSpace(msg), []byte("ping")) {
					_ = writeWS(conn, []byte("pong"))
					continue
				}
				takeSport(msg)
			}
		}()
		time.Sleep(time.Second)
	}
}

func readPrices(conn *websocket.Conn) {
	for {
		_ = conn.SetReadDeadline(time.Now().Add(time.Minute))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			log.Printf("Спорт: сокет цен закрылся: %v", err)
			return
		}
		if bytes.Equal(bytes.TrimSpace(msg), []byte("ping")) {
			_ = writeWS(conn, []byte("pong"))
			continue
		}
		takePrices(msg)
	}
}

func publishTokens(events []Event) {
	ids := tokenList(events)
	feedMu.Lock()
	if sameIDs(watched, ids) {
		feedMu.Unlock()
		return
	}
	watched = ids
	conn := marketConn
	feedMu.Unlock()
	if conn == nil || len(ids) == 0 {
		return
	}
	if err := writeWS(conn, subMsg(ids)); err != nil {
		log.Printf("Спорт: не подписался на цены: %v", err)
	}
}

func subMsg(ids []string) []byte {
	body, _ := json.Marshal(map[string]any{
		"assets_ids":             ids,
		"type":                   "market",
		"custom_feature_enabled": true,
	})
	return body
}

func writeWS(conn *websocket.Conn, msg []byte) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return conn.WriteMessage(websocket.TextMessage, msg)
}

func tokenList(events []Event) []string {
	seen := map[string]bool{}
	var ids []string
	for _, ev := range events {
		for _, o := range ev.Outcomes {
			if o.token != "" && !seen[o.token] {
				seen[o.token] = true
				ids = append(ids, o.token)
			}
		}
	}
	sort.Strings(ids)
	return ids
}

func sameIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func takePrices(msg []byte) {
	msg = bytes.TrimSpace(msg)
	if len(msg) == 0 || msg[0] == '[' {
		var batch []json.RawMessage
		if len(msg) == 0 || json.Unmarshal(msg, &batch) != nil {
			return
		}
		for _, item := range batch {
			takePrice(item)
		}
		return
	}
	takePrice(msg)
}

func takePrice(msg []byte) {
	var env struct {
		EventType string `json:"event_type"`
		AssetID   string `json:"asset_id"`
		BestBid   string `json:"best_bid"`
		BestAsk   string `json:"best_ask"`
		Changes   []struct {
			AssetID string `json:"asset_id"`
			BestBid string `json:"best_bid"`
			BestAsk string `json:"best_ask"`
		} `json:"price_changes"`
	}
	if json.Unmarshal(msg, &env) != nil {
		return
	}
	if env.EventType == "price_change" {
		for _, c := range env.Changes {
			if p, ok := mid(c.BestBid, c.BestAsk); ok {
				notePrice(c.AssetID, p)
			}
		}
	}
	if env.EventType == "best_bid_ask" {
		if p, ok := mid(env.BestBid, env.BestAsk); ok {
			notePrice(env.AssetID, p)
		}
	}
}

func takeSport(msg []byte) {
	var u struct {
		Slug   string          `json:"slug"`
		Live   bool            `json:"live"`
		Ended  bool            `json:"ended"`
		Score  string          `json:"score"`
		Status string          `json:"status"`
		GameID json.RawMessage `json:"gameId"`
	}
	if json.Unmarshal(msg, &u) != nil {
		return
	}
	if !u.Live && !u.Ended && !strings.EqualFold(u.Status, "InProgress") && !scored(u.Score) {
		return
	}
	markDead(u.Slug)
	markDead(rawID(u.GameID))
}

func scored(score string) bool {
	switch strings.TrimSpace(score) {
	case "", "0-0", "0-0-0", "0:0":
		return false
	default:
		return true
	}
}

func mid(bid, ask string) (float64, bool) {
	b, eb := strconv.ParseFloat(bid, 64)
	a, ea := strconv.ParseFloat(ask, 64)
	if eb == nil && ea == nil && b > 0 && a > 0 && b < 1 && a < 1 {
		return (b + a) / 2, true
	}
	if eb == nil && b > 0 && b < 1 {
		return b, true
	}
	if ea == nil && a > 0 && a < 1 {
		return a, true
	}
	return 0, false
}

func notePrice(token string, p float64) {
	if token == "" {
		return
	}
	feedMu.Lock()
	prices[token] = p
	feedMu.Unlock()
}

func priceOf(token string) (float64, bool) {
	if token == "" {
		return 0, false
	}
	feedMu.Lock()
	p, ok := prices[token]
	feedMu.Unlock()
	return p, ok
}

func markDead(key string) {
	if key == "" {
		return
	}
	feedMu.Lock()
	deadGames[key] = true
	feedMu.Unlock()
}

func dead(key string) bool {
	if key == "" {
		return false
	}
	feedMu.Lock()
	ok := deadGames[key]
	feedMu.Unlock()
	return ok
}

func applyLive(in []Event) []Event {
	now := time.Now()
	out := make([]Event, 0, len(in))
	for _, ev := range in {
		if !ev.Start.After(now) || dead(ev.slug) || dead(ev.game) {
			continue
		}
		offers := make([]Outcome, 0, len(ev.Outcomes))
		for _, o := range ev.Outcomes {
			if p, ok := priceOf(o.token); ok {
				cents, ok := haircut(p)
				if !ok {
					continue
				}
				o.cents = cents
				o.Odds = float64(cents) / 100
			}
			offers = append(offers, o)
		}
		if len(offers) == 0 {
			continue
		}
		ev.Outcomes = offers
		out = append(out, ev)
	}
	return out
}

func sameOdds(shown float64, cents int) bool {
	if shown <= 0 {
		return false
	}
	return int(math.Round(shown*100+1e-6)) == cents
}

func tokenAt(raw string, i int) string {
	ids := parseStrings(raw)
	if i < 0 || i >= len(ids) {
		return ""
	}
	return ids[i]
}

func rawID(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	s = strings.Trim(s, `"`)
	if s == "" || s == "null" || s == "0" {
		return ""
	}
	if i := strings.IndexByte(s, '.'); i > 0 {
		s = s[:i]
	}
	return s
}
