package casino

import (
	"log"
	"math/rand/v2"
	"net/http"
)

const slotStops = 64

type slotStop struct {
	symbol string
	weight int
}

var slotReels = [3][]slotStop{
	{
		{"seven", 1}, {"blank", 6}, {"cherry", 4}, {"blank", 2}, {"plum", 4}, {"blank", 2},
		{"bar", 3}, {"blank", 2}, {"bell", 3}, {"blank", 1}, {"cherry", 4}, {"blank", 2},
		{"plum", 4}, {"blank", 1}, {"bar", 3}, {"blank", 2}, {"bell", 3}, {"blank", 1},
		{"cherry", 4}, {"blank", 2}, {"plum", 4}, {"blank", 6},
	},
	{
		{"seven", 1}, {"blank", 6}, {"bell", 3}, {"blank", 2}, {"plum", 4}, {"blank", 1},
		{"cherry", 5}, {"blank", 2}, {"bar", 3}, {"blank", 1}, {"bell", 3}, {"blank", 2},
		{"plum", 4}, {"blank", 1}, {"cherry", 5}, {"blank", 2}, {"bar", 3}, {"blank", 1},
		{"bell", 3}, {"blank", 2}, {"plum", 4}, {"blank", 6},
	},
	{
		{"seven", 1}, {"blank", 6}, {"plum", 4}, {"blank", 2}, {"bell", 3}, {"blank", 2},
		{"bar", 3}, {"blank", 2}, {"plum", 4}, {"blank", 1}, {"cherry", 5}, {"blank", 2},
		{"bell", 3}, {"blank", 1}, {"plum", 4}, {"blank", 2}, {"bar", 3}, {"blank", 1},
		{"bell", 3}, {"blank", 2}, {"plum", 4}, {"blank", 6},
	},
}

type slotResult struct {
	Reels      [3][3]string `json:"reels"`
	Multiplier float64      `json:"multiplier"`
	Payout     int          `json:"payout"`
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

func slotWindow(virtual [3]int) slotResult {
	var res slotResult
	var line [3]string
	for i, reel := range slotReels {
		res.Reels[i][0], res.Reels[i][1], res.Reels[i][2] = slotAt(reel, virtual[i])
		line[i] = res.Reels[i][1]
	}
	res.Multiplier = slotMultiplier(line)
	return res
}

func slotSpin() slotResult {
	var virtual [3]int
	for i := range virtual {
		virtual[i] = rand.IntN(slotStops)
	}
	return slotWindow(virtual)
}

func handleSlots(w http.ResponseWriter, r *http.Request, p player) {
	var req struct {
		ID    string `json:"id"`
		Stake int    `json:"stake"`
	}
	if !readJSON(w, r, &req) || badBetID(w, req.ID) {
		return
	}
	if err := validStake(req.Stake); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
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
