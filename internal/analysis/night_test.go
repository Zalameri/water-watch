package analysis

import "testing"

func TestNightTestStatuses(t *testing.T) {
	cases := []struct {
		name          string
		start, end, h float64
		status        string
		litres        float64
		perHour       float64
	}{
		{"meter did not move", 100.000, 100.000, 8, "none", 0, 0},
		{"one litre over eight hours", 100.000, 100.001, 8, "slight", 1, 0.13},
		{"dripping toilet", 100.000, 100.024, 8, "possible_leak", 24, 3},
		{"just under the likely threshold", 100.000, 100.039, 8, "possible_leak", 39, 4.88},
		{"exactly 5 litres an hour", 100.000, 100.040, 8, "likely_leak", 40, 5},
		{"clear leak", 100.000, 100.080, 8, "likely_leak", 80, 10},
	}
	for _, c := range cases {
		got, err := NightTest(c.start, c.end, c.h)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Status != c.status || got.Litres != c.litres || got.LitresPerHour != c.perHour {
			t.Errorf("%s: got %+v, want status=%s litres=%v perHour=%v", c.name, got, c.status, c.litres, c.perHour)
		}
	}
}

func TestNightTestMonthlyWaste(t *testing.T) {
	got, err := NightTest(10, 10.060, 6) // 60 L in 6 h = 10 L/h -> 10*24*30 = 7200 L = 7.2 m3
	if err != nil || got.MonthlyWasteM3 != 7.2 {
		t.Fatalf("got %+v err %v, want 7.2 m3 a month", got, err)
	}
}

func TestNightTestRejectsImpossibleInput(t *testing.T) {
	bad := [][3]float64{
		{100, 99.9, 8},  // meter went backwards
		{-1, 5, 8},      // negative reading
		{100, 100, 0.5}, // too short
		{100, 100, 30},  // longer than a day
		{100, 100, -2},
	}
	for _, b := range bad {
		if _, err := NightTest(b[0], b[1], b[2]); err == nil {
			t.Errorf("NightTest(%v) should fail", b)
		}
	}
}
