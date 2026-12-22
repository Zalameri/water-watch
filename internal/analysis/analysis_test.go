package analysis

import (
	"fmt"
	"math"
	"testing"
	"time"
)

// series builds readings every `step` days starting 2026-01-01 from per-day usage values.
func series(step int, perDay []float64) []Reading {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rs := []Reading{{Date: start.Format(dateLayout), Value: 100}}
	v := 100.0
	for i, p := range perDay {
		v += p * float64(step)
		rs = append(rs, Reading{Date: start.AddDate(0, 0, (i+1)*step).Format(dateLayout), Value: v})
	}
	return rs
}

func steady(n int) []float64 {
	xs := make([]float64, n)
	for i := range xs {
		xs[i] = 0.50 + float64(i%3)*0.02 // 0.50, 0.52, 0.54 ...
	}
	return xs
}

func TestIntervalsAveragePerDay(t *testing.T) {
	iv := Intervals([]Reading{{"2026-01-01", 10}, {"2026-01-04", 11.5}, {"2026-01-05", 12}})
	if len(iv) != 2 {
		t.Fatalf("want 2 intervals, got %d", len(iv))
	}
	if iv[0].Days != 3 || iv[0].PerDay != 0.5 || iv[0].Total != 1.5 {
		t.Errorf("first interval wrong: %+v", iv[0])
	}
	if iv[1].PerDay != 0.5 {
		t.Errorf("second interval wrong: %+v", iv[1])
	}
}

func TestIntervalsSortsAndSkipsBadPairs(t *testing.T) {
	iv := Intervals([]Reading{{"2026-01-05", 12}, {"2026-01-01", 10}, {"2026-01-01", 10}, {"2026-01-09", 5}})
	// sorted: 01-01(10), 01-01(10) same day skipped, 01-05(12) ok, 01-09(5) decreasing skipped
	if len(iv) != 1 || iv[0].To != "2026-01-05" {
		t.Fatalf("unexpected intervals: %+v", iv)
	}
}

func TestNotEnoughData(t *testing.T) {
	r := Analyze(series(3, steady(MinIntervals-1)))
	if r.Enough {
		t.Fatal("should not judge with so little data")
	}
	if len(r.Findings) != 0 {
		t.Fatalf("no findings expected, got %+v", r.Findings)
	}
	if r.Summary.AvgPerDay <= 0 {
		t.Error("summary should still be filled")
	}
}

func TestEmpty(t *testing.T) {
	r := Analyze(nil)
	if r.Enough || len(r.Intervals) != 0 || r.Findings == nil {
		t.Fatalf("unexpected: %+v", r)
	}
}

func TestSteadyUsageHasNoFindings(t *testing.T) {
	r := Analyze(series(3, steady(20)))
	if !r.Enough || len(r.Findings) != 0 {
		t.Fatalf("steady usage must be quiet: %+v", r.Findings)
	}
}

func TestSpikeIsFlagged(t *testing.T) {
	usage := steady(20)
	usage[8] = 2.4 // one very high interval in the middle
	r := Analyze(series(3, usage))
	if len(r.Findings) != 1 || r.Findings[0].Type != "spike" {
		t.Fatalf("want one spike, got %+v", r.Findings)
	}
	if r.Findings[0].PerDay != 2.4 {
		t.Errorf("wrong spike value %+v", r.Findings[0])
	}
}

func TestSmallBumpIsNotASpike(t *testing.T) {
	usage := steady(20)
	usage[8] = 0.65 // 25% above normal: ordinary variation
	r := Analyze(series(3, usage))
	if len(r.Findings) != 0 {
		t.Fatalf("small bump must not be flagged: %+v", r.Findings)
	}
}

func TestSustainedRiseIsFlaggedOnceWithoutSpikes(t *testing.T) {
	usage := append(steady(15), 0.9, 0.95, 0.92, 0.94)
	r := Analyze(series(3, usage))
	if len(r.Findings) != 1 || r.Findings[0].Type != "sustained_rise" {
		t.Fatalf("want exactly one sustained_rise, got %+v", r.Findings)
	}
	f := r.Findings[0]
	if f.PerDay < 0.9 || f.Baseline > 0.55 {
		t.Errorf("numbers look wrong: %+v", f)
	}
}

func TestSustainedRiseRunExtendsBackwards(t *testing.T) {
	usage := append(steady(14), 0.9, 0.9, 0.9, 0.9, 0.9)
	r := Analyze(series(3, usage))
	iv := r.Intervals
	if len(r.Findings) != 1 || r.Findings[0].From != iv[14].From {
		t.Fatalf("run should start at the first high interval: %+v", r.Findings)
	}
}

func TestIrregularGapsAreAveraged(t *testing.T) {
	// 7-day gaps with the same per-day usage must look the same as 3-day gaps.
	r := Analyze(series(7, steady(12)))
	if len(r.Findings) != 0 {
		t.Fatalf("unexpected findings: %+v", r.Findings)
	}
	if got := r.Intervals[0].Days; got != 7 {
		t.Fatalf("want 7-day intervals, got %d", got)
	}
}

func TestMonthlyEstimate(t *testing.T) {
	r := Analyze(series(1, []float64{1, 1, 1, 1, 1, 1, 1}))
	if r.Summary.AvgPerDay != 1 || r.Summary.MonthlyEstimate != 30 {
		t.Fatalf("summary wrong: %+v", r.Summary)
	}
}

func TestMedianAndMAD(t *testing.T) {
	cases := []struct {
		in   []float64
		want float64
	}{{nil, 0}, {[]float64{3}, 3}, {[]float64{1, 3}, 2}, {[]float64{5, 1, 3}, 3}}
	for _, c := range cases {
		if got := median(c.in); got != c.want {
			t.Errorf("median(%v)=%v want %v", c.in, got, c.want)
		}
	}
	if got := mad([]float64{1, 2, 3, 4, 100}, 3); got != 1 {
		t.Errorf("mad=%v want 1", got)
	}
}

func ExampleAnalyze() {
	r := Analyze(series(3, append(steady(15), 0.9, 0.95, 0.92)))
	fmt.Println(r.Findings[0].Type)
	// Output: sustained_rise
}

// A leak that has been running for longer than the normal period must still be
// found: 6 normal intervals followed by 10 elevated ones (the old median-of-everything
// baseline was pulled up by the leak itself and missed it).
func TestLongRunningLeakIsStillFlagged(t *testing.T) {
	usage := append(steady(6), 0.9, 0.92, 0.95, 0.9, 0.93, 0.94, 0.91, 0.95, 0.92, 0.94)
	res := Analyze(series(3, usage))
	var found *Finding
	for i := range res.Findings {
		if res.Findings[i].Type == "sustained_rise" {
			found = &res.Findings[i]
		}
	}
	if found == nil {
		t.Fatalf("long-running leak not flagged: %+v", res.Findings)
	}
	if found.Baseline > 0.56 {
		t.Errorf("baseline should be the normal period (about 0.52), got %v", found.Baseline)
	}
}

// A steady household that simply has a higher use for the whole history must not
// be flagged just because the split search tries many start points.
func TestSteadyHighUsageIsNotALeak(t *testing.T) {
	if res := Analyze(series(3, steady(14))); len(res.Findings) != 0 {
		t.Errorf("steady usage flagged: %+v", res.Findings)
	}
}

// The chart draws a "usual use" line from Summary.Baseline, also while there is too little data to judge.
func TestSummaryBaselineIsMedianEvenWithLittleData(t *testing.T) {
	r := Analyze(series(3, []float64{0.4, 0.5, 0.9}))
	if r.Enough {
		t.Fatal("three intervals are too few to judge")
	}
	if r.Summary.Baseline != 0.5 {
		t.Errorf("baseline should be the median 0.5, got %v", r.Summary.Baseline)
	}
}

func TestSustainedRiseCarriesMonthlyExtra(t *testing.T) {
	r := Analyze(series(3, append(steady(15), 0.9, 0.95, 0.92, 0.94)))
	f := r.Findings[0]
	want := math.Round((f.PerDay-f.Baseline)*30*1000) / 1000
	if f.ExtraMonthly <= 0 || f.ExtraMonthly != want {
		t.Errorf("ExtraMonthly = %v, want %v (perDay %v, baseline %v)", f.ExtraMonthly, want, f.PerDay, f.Baseline)
	}
}

func TestSpikeIsNotProjectedForward(t *testing.T) {
	usage := steady(15)
	usage[7] = 3.0
	r := Analyze(series(3, usage))
	if len(r.Findings) != 1 || r.Findings[0].Type != "spike" {
		t.Fatalf("want one spike, got %+v", r.Findings)
	}
	if r.Findings[0].ExtraMonthly != 0 {
		t.Errorf("a one-off spike must not carry a monthly projection: %+v", r.Findings[0])
	}
}
