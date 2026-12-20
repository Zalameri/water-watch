package analysis

import (
	"errors"
	"math"
)

// Limits of the night test.
const (
	NightMinHours = 1.0  // shorter than this is too short to see a slow leak on a meter
	NightMaxHours = 24.0 // longer than this is not an "everything is closed" test any more

	slightLitresPerHour = 1.0 // below this: probably meter rounding or a toilet valve settling
	likelyLitresPerHour = 5.0 // from this: a real flow, check toilets, taps and the tank float
)

// ErrNightInput is returned for readings or hours that cannot be a night test.
var ErrNightInput = errors.New("night test: need start and end readings (end >= start) and 1 to 24 hours between them")

// NightResult explains one night test: two meter readings taken with every tap closed.
type NightResult struct {
	Status         string  `json:"status"` // "none", "slight", "possible_leak" or "likely_leak"
	Litres         float64 `json:"litres"`
	LitresPerHour  float64 `json:"litresPerHour"`
	MonthlyWasteM3 float64 `json:"monthlyWasteM3"` // if the same flow ran for a whole 30-day month
	// Checks lists where to look first, as language-neutral codes the UI turns into text:
	// "toilet", "tank_float", "taps", "outdoor". Empty when the meter did not move.
	Checks []string `json:"checks"`
}

// checksFor returns the places to inspect, most common cause first. This is a rule of thumb
// (a toilet that keeps refilling is the usual home leak), not a diagnosis.
func checksFor(status string) []string {
	switch status {
	case "slight":
		return []string{"toilet"}
	case "possible_leak":
		return []string{"toilet", "taps", "tank_float"}
	case "likely_leak":
		return []string{"toilet", "tank_float", "taps", "outdoor"}
	}
	return []string{}
}

// NightTest compares the meter before and after a period in which nobody used water.
// Any movement means water is flowing somewhere. The thresholds are rough rules of thumb,
// not a plumbing standard, so the result is a hint to go and look, never a diagnosis.
func NightTest(startM3, endM3, hours float64) (NightResult, error) {
	for _, x := range []float64{startM3, endM3, hours} {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return NightResult{}, ErrNightInput
		}
	}
	if startM3 < 0 || endM3 < startM3 || hours < NightMinHours || hours > NightMaxHours {
		return NightResult{}, ErrNightInput
	}
	litres := math.Round((endM3-startM3)*1000*10) / 10
	perHour := math.Round(litres/hours*100) / 100
	res := NightResult{Litres: litres, LitresPerHour: perHour}
	switch {
	case perHour <= 0:
		res.Status = "none"
	case perHour < slightLitresPerHour:
		res.Status = "slight"
	case perHour < likelyLitresPerHour:
		res.Status = "possible_leak"
	default:
		res.Status = "likely_leak"
	}
	res.MonthlyWasteM3 = round3(perHour * 24 * daysPerMonth / 1000)
	res.Checks = checksFor(res.Status)
	return res, nil
}
