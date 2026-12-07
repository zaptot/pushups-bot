package casino

import (
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"strings"
)

const slotStops = 64

type slotStop struct {
	symbol string
	weight int
}

var slotReels = [3][]slotStop{
	{
		{"seven", 1}, {"lemon", 6}, {"cherry", 4}, {"lemon", 2}, {"plum", 4}, {"lemon", 2},
		{"bar", 3}, {"lemon", 2}, {"bell", 3}, {"lemon", 1}, {"cherry", 4}, {"lemon", 2},
		{"plum", 4}, {"lemon", 1}, {"bar", 3}, {"lemon", 2}, {"bell", 3}, {"lemon", 1},
		{"cherry", 4}, {"lemon", 2}, {"plum", 4}, {"lemon", 6},
	},
	{
		{"seven", 1}, {"lemon", 6}, {"bell", 3}, {"lemon", 2}, {"plum", 4}, {"lemon", 1},
		{"cherry", 5}, {"lemon", 2}, {"bar", 3}, {"lemon", 1}, {"bell", 3}, {"lemon", 2},
		{"plum", 4}, {"lemon", 1}, {"cherry", 5}, {"lemon", 2}, {"bar", 3}, {"lemon", 1},
		{"bell", 3}, {"lemon", 2}, {"plum", 4}, {"lemon", 6},
	},
	{
		{"seven", 1}, {"lemon", 6}, {"plum", 4}, {"lemon", 2}, {"bell", 3}, {"lemon", 2},
		{"bar", 3}, {"lemon", 2}, {"plum", 4}, {"lemon", 1}, {"cherry", 5}, {"lemon", 2},
		{"bell", 3}, {"lemon", 1}, {"plum", 4}, {"lemon", 2}, {"bar", 3}, {"lemon", 1},
		{"bell", 3}, {"lemon", 2}, {"plum", 4}, {"lemon", 6},
	},
}

type slotResult struct {
	Reels      [3][3]string `json:"reels"`
	Multiplier float64      `json:"multiplier"`
	Payout     int          `json:"payout"`
	Line       string       `json:"line,omitempty"`
	Hits       []int        `json:"hits,omitempty"`
}

func slotAt(reel []slotStop, virtual int) (above, line, below string) {
	n := len(reel)
	idx := 0
	acc := 0
	for i, stop := range reel {
		acc += stop.weight
		if virtual < acc {
			idx = i
			break
		}
	}
	return reel[(idx+n-1)%n].symbol, reel[idx].symbol, reel[(idx+1)%n].symbol
}

func slotMultiplier(line [3]string) float64 {
	if line[0] == line[1] && line[1] == line[2] {
		switch line[0] {
		case "seven":
			return 100
		case "bar":
			return 150
		case "bell":
			return 50
		case "plum":
			return 25
		case "cherry":
			return 15
		}
	}
	if line[0] == "cherry" && line[1] == "cherry" {
		return 6
	}
	if line[0] == "cherry" {
		return 2
	}
	return 0
}

func slotTitle(symbol string) string {
	switch symbol {
	case "seven":
		return "Три семёрки"
	case "bar":
		return "Три BAR"
	case "bell":
		return "Три колокола"
	case "plum":
		return "Три сливы"
	case "cherry":
		return "Три вишни"
	default:
		return ""
	}
}

func slotCall(line [3]string) (string, []int, float64) {
	mult := slotMultiplier(line)
	switch {
	case mult > 0 && line[0] == line[1] && line[1] == line[2]:
		return slotTitle(line[0]), []int{0, 1, 2}, mult
	case line[0] == "cherry" && line[1] == "cherry":
		return "Две вишни", []int{0, 1}, mult
	case line[0] == "cherry":
		return "Вишня", []int{0}, mult
	default:
		return "", nil, 0
	}
}

func slotWindow(virtual [3]int) slotResult {
	var res slotResult
	var line [3]string
	for i, reel := range slotReels {
		res.Reels[i][0], res.Reels[i][1], res.Reels[i][2] = slotAt(reel, virtual[i])
		line[i] = res.Reels[i][1]
	}
	res.Line, res.Hits, res.Multiplier = slotCall(line)
	return res
}

func slotsTester(names ...string) bool {
	for _, name := range names {
		if strings.EqualFold(strings.TrimSpace(name), "kawasaki") {
			return true
		}
	}
	return false
}

func slotStakeMin(p player) int {
	if p.slotsMin > 0 {
		return p.slotsMin
	}
	return stakeMin
}

func slotSpin() slotResult {
	var virtual [3]int
	for i := range virtual {
		virtual[i] = rand.IntN(slotStops)
	}
	return slotWindow(virtual)
}

func fmtStake(min int) string {
	return fmt.Sprintf("Ставка — от %d до %d поинтов", min, stakeMax)
}

func handleSlots(w http.ResponseWriter, r *http.Request, p player) {
	var req struct {
		ID    string `json:"id"`
		Stake int    `json:"stake"`
	}
	if !readJSON(w, r, &req) || badBetID(w, req.ID) {
		return
	}
	minStake := slotStakeMin(p)
	if req.Stake < minStake || req.Stake > stakeMax {
		writeError(w, http.StatusUnprocessableEntity, fmtStake(minStake))
		return
	}
	res := slotSpin()
	if tooFastBet(w, req.ID, p) {
		return
	}
	res.Payout = roundPayout(req.Stake, res.Multiplier)
	log.Printf("Слоты %d: ставка %d, %v, x%.0f, выигрыш %d", p.UserID, req.Stake, [3]string{res.Reels[0][1], res.Reels[1][1], res.Reels[2][1]}, res.Multiplier, res.Payout)
	raw, err := settle(bet{
		ID: req.ID, GuildID: p.GuildID, UserID: p.UserID, Name: p.Name, Game: "slots",
		Stake: req.Stake, Multiplier: res.Multiplier, Payout: res.Payout, Result: res,
	}, true)
	respondBet(w, raw, err, p)
}
