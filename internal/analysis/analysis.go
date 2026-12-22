// Package analysis turns cumulative water-meter readings into daily usage and
// flags unusual usage. It uses simple, explainable statistics (median and MAD),
// not a trained model, so every finding can be explained to the user.
package analysis

import (
	"math"
	"sort"
	"time"
)

const (
	dateLayout = "2006-01-02"
	// MinIntervals is the number of usage intervals needed before we judge anything.
	MinIntervals = 6
	// RecentRun is how many latest intervals are checked for a sustained rise.
	RecentRun = 3

	spikeZ          = 3.5  // robust z-score needed to call one interval a spike
	spikeRatio      = 1.5  // ...and it must also be at least 1.5x the usual usage
	sustainedRatio  = 1.3  // every interval in a run must be 1.3x the usual usage
	minScaleRatio   = 0.05 // floor for the spread, as a share of the median
	daysPerMonth    = 30.0
	madToSigma      = 1.4826
	minEarlierCount = 3
)

// Reading is one meter reading: a date (YYYY-MM-DD) and the cumulative value in m3.
type Reading struct {
	Date  string  `json:"date"`
	Value float64 `json:"value"`
}

// Interval is the usage between two consecutive readings, averaged per day.
type Interval struct {
	From   string  `json:"from"`
	To     string  `json:"to"`
	Days   int     `json:"days"`
	Total  float64 `json:"total"`
	PerDay float64 `json:"perDay"`
}

// Finding is something the user should look at.
// Type is "spike" (one interval far above normal) or "sustained_rise"
// (the latest intervals are all well above normal, a possible leak).
type Finding struct {
	Type     string  `json:"type"`
	From     string  `json:"from"`
	To       string  `json:"to"`
	PerDay   float64 `json:"perDay"`
	Baseline float64 `json:"baseline"`
	// ExtraMonthly is how many m³ a month the rise costs if it carries on: (perDay - baseline) * 30.
	// Only set for "sustained_rise"; a one-off spike is not projected forward.
	ExtraMonthly float64 `json:"extraMonthly,omitempty"`
}

// Summary holds the headline numbers.
type Summary struct {
	Readings        int     `json:"readings"`
	AvgPerDay       float64 `json:"avgPerDay"`
	MonthlyEstimate float64 `json:"monthlyEstimate"`
	Baseline        float64 `json:"baseline"`
}

// Result is the full analysis returned to the UI.
type Result struct {
	Enough      bool       `json:"enough"`
	MinReadings int        `json:"minReadings"`
	Intervals   []Interval `json:"intervals"`
	Findings    []Finding  `json:"findings"`
	Summary     Summary    `json:"summary"`
}

// Intervals converts readings into per-day usage. Readings are sorted by date;
// pairs on the same day or with a decreasing value are skipped.
func Intervals(readings []Reading) []Interval {
	rs := append([]Reading(nil), readings...)
	sort.Slice(rs, func(i, j int) bool { return rs[i].Date < rs[j].Date })
	out := []Interval{}
	for i := 1; i < len(rs); i++ {
		a, errA := time.Parse(dateLayout, rs[i-1].Date)
		b, errB := time.Parse(dateLayout, rs[i].Date)
		if errA != nil || errB != nil {
			continue
		}
		days := int(b.Sub(a).Hours()/24 + 0.5)
		total := rs[i].Value - rs[i-1].Value
		if days <= 0 || total < 0 {
			continue
		}
		out = append(out, Interval{From: rs[i-1].Date, To: rs[i].Date, Days: days, Total: round3(total), PerDay: round3(total / float64(days))})
	}
	return out
}

// Analyze computes usage, a summary and findings.
func Analyze(readings []Reading) Result {
	iv := Intervals(readings)
	res := Result{MinReadings: MinIntervals + 1, Intervals: iv, Findings: []Finding{}}
	res.Summary.Readings = len(readings)
	if len(iv) == 0 {
		return res
	}
	var total float64
	days := 0
	perDay := make([]float64, len(iv))
	for i, x := range iv {
		total += x.Total
		days += x.Days
		perDay[i] = x.PerDay
	}
	res.Summary.AvgPerDay = round3(total / float64(days))
	res.Summary.MonthlyEstimate = round3(res.Summary.AvgPerDay * daysPerMonth)
	res.Summary.Baseline = round3(median(perDay))
	if len(iv) < MinIntervals {
		return res
	}
	res.Enough = true
	res.Findings = detect(iv)
	return res
}

func detect(iv []Interval) []Finding {
	findings := []Finding{}
	n := len(iv)
	perDay := make([]float64, n)
	for i, x := range iv {
		perDay[i] = x.PerDay
	}

	// 1) Sustained rise: the latest run is all well above what came before.
	// Try every possible start of the run (longest run first) and compare it with
	// the median of the intervals before it. A leak that has already lasted longer
	// than the normal period would otherwise pull a whole-history median up and hide itself.
	runStart := n // index where the run starts; n means "no run"
	for start := minEarlierCount; start <= n-RecentRun; start++ {
		earlier := median(perDay[:start])
		if earlier > 0 && allAtLeast(perDay[start:], earlier*sustainedRatio) {
			runStart = start
			findings = append(findings, Finding{
				Type: "sustained_rise", From: iv[runStart].From, To: iv[n-1].To,
				PerDay: round3(median(perDay[runStart:])), Baseline: round3(earlier),
			})
			last := &findings[len(findings)-1]
			last.ExtraMonthly = round3((last.PerDay - last.Baseline) * daysPerMonth)
			break
		}
	}

	// 2) Spikes: a single interval far above the usual usage (ignoring the run above).
	med := median(perDay)
	scale := madToSigma * mad(perDay, med)
	if floor := minScaleRatio * med; scale < floor {
		scale = floor
	}
	if scale > 0 {
		for i := 0; i < runStart && i < n; i++ {
			z := (perDay[i] - med) / scale
			if z >= spikeZ && perDay[i] >= med*spikeRatio {
				findings = append(findings, Finding{Type: "spike", From: iv[i].From, To: iv[i].To, PerDay: perDay[i], Baseline: round3(med)})
			}
		}
	}
	return findings
}

func allAtLeast(xs []float64, min float64) bool {
	for _, x := range xs {
		if x < min {
			return false
		}
	}
	return true
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m]
	}
	return (s[m-1] + s[m]) / 2
}

// mad is the median absolute deviation around center.
func mad(xs []float64, center float64) float64 {
	d := make([]float64, len(xs))
	for i, x := range xs {
		d[i] = math.Abs(x - center)
	}
	return median(d)
}

func round3(x float64) float64 { return math.Round(x*1000) / 1000 }
