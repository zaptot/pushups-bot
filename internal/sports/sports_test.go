package sports

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestLiveQuote(t *testing.T) {
	takePrices([]byte(`{"event_type":"price_change","price_changes":[{"asset_id":"tok-live","best_bid":"0.40","best_ask":"0.42"}]}`))
	p, ok := priceOf("tok-live")
	if !ok || math.Abs(p-0.41) > 1e-9 {
		t.Fatalf("цена %v %v", p, ok)
	}
	takeSport([]byte(`{"slug":"a-b","live":true,"score":"1-0","gameId":5}`))
	if !dead("a-b") || !dead("5") {
		t.Fatal("матч должен закрыться")
	}
	if dead("") || scored("0-0") || !scored("1-0") {
		t.Fatal("счёт")
	}
	if !sameOdds(float64(190)/100, 190) || sameOdds(1.5, 190) || sameOdds(0, 190) {
		t.Fatal("сравнение кэфа")
	}
}

func TestStakeAllowed(t *testing.T) {
	if err := stakeAllowed(1, 1); err != nil {
		t.Fatal(err)
	}
	err := stakeAllowed(1, 10)
	if !errors.Is(err, ErrStake) || err.Error() != "Ставка — от 10 до 1000 поинтов" {
		t.Fatalf("%v", err)
	}
	if stakeAllowed(1001, 1) == nil || stakeAllowed(0, 1) == nil {
		t.Fatal("потолок")
	}
}

func TestHaircut(t *testing.T) {
	cents, ok := haircut(0.5)
	if !ok || cents != 190 {
		t.Fatalf("0.5 -> %d %v", cents, ok)
	}
	if _, ok := haircut(0.95); ok {
		t.Fatal("0.95 должен скрыться")
	}
	cents, ok = haircut(0.02)
	if !ok || cents != 4750 {
		t.Fatalf("0.02 -> %d %v", cents, ok)
	}
	for _, p := range []float64{0, 1, -1, math.NaN()} {
		if _, ok := haircut(p); ok {
			t.Fatalf("%v не должен давать кэф", p)
		}
	}
	if payout(10, 190) != 19 || payout(1000, 202) != 2020 || payout(10, 101) != 10 {
		t.Fatalf("выплата %d %d %d", payout(10, 190), payout(1000, 202), payout(10, 101))
	}
}

func TestCollect(t *testing.T) {
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	events := collect(now, []rawEvent{
		{
			ID: "1", Title: "Ipswich Town FC vs. Newcastle United FC", StartTime: "2026-12-12T15:00:00Z", sport: "epl",
			Markets: []rawMarket{
				{ConditionID: "0xhome", SportsMarketType: "moneyline", Question: "Will Ipswich Town FC win on 2026-12-12?", Outcomes: `["Yes","No"]`, OutcomePrices: `["0.265","0.735"]`},
				{ConditionID: "0xdraw", SportsMarketType: "moneyline", Question: "Will Ipswich Town FC vs. Newcastle United FC end in a draw?", Outcomes: `["Yes","No"]`, OutcomePrices: `["0.265","0.735"]`},
				{ConditionID: "0xaway", SportsMarketType: "moneyline", Question: "Will Newcastle United FC win on 2026-12-12?", Outcomes: `["Yes","No"]`, OutcomePrices: `["0.47","0.53"]`},
				{ConditionID: "0xou", SportsMarketType: "totals", Question: "Over 2.5", Outcomes: `["Over","Under"]`, OutcomePrices: `["0.5","0.5"]`},
			},
		},
		{
			ID: "2", Title: "Old match", StartTime: "2026-12-01T15:00:00Z",
			Markets: []rawMarket{{ConditionID: "0xold", SportsMarketType: "moneyline", Outcomes: `["A","B"]`, OutcomePrices: `["0.4","0.6"]`}},
		},
		{
			ID: "3", Title: "OldBoys vs B8", StartTime: "2026-12-08T19:00:00Z",
			Markets: []rawMarket{
				{ConditionID: "0xmap", SportsMarketType: "child_moneyline", Outcomes: `["OldBoys","B8"]`, OutcomePrices: `["0.4","0.6"]`},
				{ConditionID: "0xmatch", SportsMarketType: "moneyline", Outcomes: `["OldBoys","B8"]`, OutcomePrices: `["0.445","0.555"]`},
			},
		},
		{
			ID: "4", Title: "Too short", StartTime: "2026-12-20T12:00:00Z",
			Markets: []rawMarket{{ConditionID: "0xno", SportsMarketType: "moneyline", Question: "Will Nobody win?", Outcomes: `["Yes","No"]`, OutcomePrices: `["0.99","0.01"]`}},
		},
	})
	if len(events) != 2 {
		t.Fatalf("событий %d", len(events))
	}
	if events[0].ID != "3" || len(events[0].Outcomes) != 2 || events[0].Outcomes[0].Label != "OldBoys" {
		t.Fatalf("киберспорт %+v", events[0])
	}
	if events[0].Outcomes[0].ConditionID != "0xmatch" {
		t.Fatal("карта не должна быть в линии")
	}
	foot := events[1]
	if foot.Sport != "epl" || foot.Title == "" || len(foot.Outcomes) != 3 {
		t.Fatalf("футбол %+v", foot)
	}
	if foot.Outcomes[0].Label != "Ipswich Town FC" || foot.Outcomes[0].cents != 358 {
		t.Fatalf("хозяева %+v", foot.Outcomes[0])
	}
	if foot.Outcomes[1].Label != "Ничья" || foot.Outcomes[1].index != 0 {
		t.Fatalf("ничья %+v", foot.Outcomes[1])
	}
	if foot.Outcomes[2].Label != "Newcastle United FC" || foot.Outcomes[2].cents != 202 {
		t.Fatalf("гости %+v", foot.Outcomes[2])
	}
	start, ok := parseWhen("2026-12-12 15:00:00+00")
	if !ok || !start.Equal(time.Date(2026, 12, 12, 15, 0, 0, 0, time.FixedZone("", 0))) {
		t.Fatalf("время %v %v", start, ok)
	}
}

func TestVerdict(t *testing.T) {
	if verdict(resolution{Status: "resolved", Payouts: []float64{1_000_000, 0}}, 0) != won {
		t.Fatal("победа")
	}
	if verdict(resolution{Status: "resolved", Payouts: []float64{0, 1_000_000}}, 0) != lost {
		t.Fatal("проигрыш")
	}
	if verdict(resolution{Status: "resolved", Payouts: []float64{500_000, 500_000}}, 0) != voided {
		t.Fatal("ничья резолюции")
	}
	if verdict(resolution{Status: "proposed", Payouts: []float64{1_000_000, 0}}, 0) != wait {
		t.Fatal("черновик")
	}
	if verdict(resolution{Status: "resolved"}, 0) != wait {
		t.Fatal("без выплат ждём")
	}
	if verdict(resolution{Status: "resolved", Payouts: []float64{0, 0}}, 0) != voided {
		t.Fatal("нули")
	}
	yes := resolution{Status: "resolved", Price: []byte(`"1000000000000000000"`)}
	no := resolution{Status: "resolved", Price: []byte(`"0"`)}
	if verdict(yes, 0) != won || verdict(yes, 1) != lost || verdict(no, 0) != lost || verdict(no, 1) != won {
		t.Fatal("цена резолюции")
	}
	if verdict(resolution{Status: "resolved", Price: []byte(`"69"`)}, 0) != wait {
		t.Fatal("цена не задана")
	}
	if verdict(resolution{Status: "resolved", Price: []byte(`"500000000000000000"`)}, 0) != voided {
		t.Fatal("деление")
	}
}
