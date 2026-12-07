package casino

import "testing"

func TestSlotsOdds(t *testing.T) {
	for i, reel := range slotReels {
		sum := 0
		for _, stop := range reel {
			sum += stop.weight
		}
		if sum != slotStops {
			t.Fatalf("барабан %d: вес %d", i, sum)
		}
	}
	want := map[string]struct {
		ways int
		pay  float64
	}{
		"seven":  {1, 100},
		"bar":    {216, 150},
		"bell":   {486, 50},
		"plum":   {2304, 25},
		"cherry": {600, 15},
		"pair":   {7080, 6},
		"one":    {41472, 2},
	}
	got := map[string]int{}
	sum := 0.0
	wins := 0
	for a := range slotStops {
		for b := range slotStops {
			for c := range slotStops {
				res := slotWindow([3]int{a, b, c})
				line := [3]string{res.Reels[0][1], res.Reels[1][1], res.Reels[2][1]}
				name := slotLine(line)
				if res.Multiplier == 0 {
					if name != "" {
						t.Fatalf("комбинация %s без выплаты: %v", name, line)
					}
					continue
				}
				if want[name].pay != res.Multiplier {
					t.Fatalf("%v: x%.0f, ждали %s", line, res.Multiplier, name)
				}
				got[name]++
				wins++
				sum += res.Multiplier
			}
		}
	}
	for name, w := range want {
		if got[name] != w.ways {
			t.Errorf("%s: %d исходов, ждали %d", name, got[name], w.ways)
		}
	}
	if wins != 52159 {
		t.Errorf("выигрышных исходов %d", wins)
	}
	const payouts = 248824.0
	if sum != payouts {
		t.Fatalf("сумма выплат %.0f, ждали %.0f", sum, payouts)
	}
	const cycle = float64(slotStops * slotStops * slotStops)
	rtp := sum / cycle
	if rtp < 0.949 || rtp > 0.950 {
		t.Errorf("возврат %.4f", rtp)
	}
	sevens := slotWindow([3]int{0, 0, 0})
	for i := range sevens.Reels {
		if sevens.Reels[i] != [3]string{"lemon", "seven", "lemon"} {
			t.Errorf("барабан %d вокруг семёрки: %v", i, sevens.Reels[i])
		}
	}
	if sevens.Line != "Три семёрки" || len(sevens.Hits) != 3 {
		t.Errorf("три семёрки: %q %v", sevens.Line, sevens.Hits)
	}
	miss := slotWindow([3]int{1, 1, 1})
	for i := range miss.Reels {
		if miss.Reels[i][0] != "seven" || miss.Reels[i][1] != "lemon" || miss.Multiplier != 0 {
			t.Errorf("почти семёрка %d: %v x%.0f", i, miss.Reels[i], miss.Multiplier)
		}
	}
	if !slotsTester("Kawasaki") || slotsTester("не кавасаки") {
		t.Fatal("ник тестера")
	}
}

func slotLine(line [3]string) string {
	if line[0] == line[1] && line[1] == line[2] {
		switch line[0] {
		case "seven", "bar", "bell", "plum", "cherry":
			return line[0]
		}
	}
	if line[0] == "cherry" && line[1] == "cherry" {
		return "pair"
	}
	if line[0] == "cherry" {
		return "one"
	}
	return ""
}
