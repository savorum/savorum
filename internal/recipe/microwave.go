package recipe

import (
	"math"
	"math/big"
	"time"
)

// MicrowaveEstimate explains a display/timer estimate without replacing the
// authored assertion that supplied its basis.
type MicrowaveEstimate struct {
	Original       DurationExpression `json:"original"`
	Estimated      DurationExpression `json:"estimated,omitzero"`
	SourceWatts    int                `json:"source_watts,omitempty"`
	TargetWatts    int                `json:"target_watts,omitempty"`
	PowerPercent   Rational           `json:"power_percent,omitempty"`
	AuthoredChoice bool               `json:"authored_choice,omitempty"`
	Applicable     bool               `json:"applicable"`
	Reason         string             `json:"reason,omitempty"`
}

// EstimateMicrowaveTime prefers a matching authored choice and scales only
// numeric manual timings when the recipe allows an estimate.
func EstimateMicrowaveTime(assertion TimingAssertion, targetWatts int) MicrowaveEstimate {
	result := MicrowaveEstimate{Original: assertion.Duration, TargetWatts: targetWatts}

	conditions := assertion.Microwave
	if conditions == nil {
		result.Reason = "not_microwave"
		return result
	}

	if targetWatts <= 0 {
		result.Reason = "target_power_missing"
		return result
	}

	if len(conditions.Restrictions) > 0 {
		result.Reason = "source_restriction"
		return result
	}

	for _, choice := range conditions.Choices {
		if microwaveEffectiveWatts(choice.RatedOutputWatts, choice.Power) != targetWatts {
			continue
		}

		result.SourceWatts = targetWatts
		if sameDurationLength(choice.Duration, assertion.Duration) {
			result.Reason = "matches_recipe"
			return result
		}

		result.Estimated = choice.Duration
		result.AuthoredChoice = true
		result.Applicable = true

		return result
	}

	if conditions.ModeText != "" || conditions.Power != nil && conditions.Power.Text != "" {
		result.Reason = "power_unresolved"
		return result
	}

	sourceWatts := microwaveEffectiveWatts(conditions.RatedOutputWatts, conditions.Power)
	if sourceWatts <= 0 {
		result.Reason = "source_power_missing"
		return result
	}

	result.SourceWatts = sourceWatts

	estimated, ok := scaleDurationExpression(assertion.Duration, sourceWatts, targetWatts)
	if !ok {
		result.Reason = "duration_not_numeric"
		return result
	}

	if sameDurationLength(estimated, assertion.Duration) {
		result.Reason = "matches_recipe"
		return result
	}

	result.Estimated = estimated
	result.Applicable = true

	if conditions.Power != nil {
		result.PowerPercent = Rational(conditions.Power.Percent)
	}

	return result
}

// microwaveEffectiveWatts resolves selected output: explicit watts, or the
// exact rational percentage of the rated output rounded half up to a watt.
func microwaveEffectiveWatts(rated int, power *MicrowavePower) int {
	if power != nil {
		if power.Watts > 0 {
			return power.Watts
		}

		if percent, err := Rational(power.Percent).Rat(); err == nil && percent.Sign() > 0 && rated > 0 {
			watts := new(big.Rat).Mul(big.NewRat(int64(rated), 100), percent)
			if rounded := roundHalfUp(watts); rounded.IsInt64() && rounded.Int64() <= math.MaxInt32 {
				return int(rounded.Int64())
			}
		}
	}

	return rated
}

func scaleDurationExpression(value DurationExpression, sourceWatts, targetWatts int) (DurationExpression, bool) {
	result := value
	result.Approximate = true
	result.SourceText = ""

	if value.Value != "" {
		duration, ok := ParseDuration(value.Value)
		if !ok {
			return DurationExpression{}, false
		}

		result.Value = FormatDuration(scaleMicrowaveDuration(duration, sourceWatts, targetWatts))

		return result, result.Value != ""
	}

	if value.Min != "" && value.Max != "" {
		minimum, minOK := ParseDuration(value.Min)

		maximum, maxOK := ParseDuration(value.Max)
		if !minOK || !maxOK {
			return DurationExpression{}, false
		}

		result.Min = FormatDuration(scaleMicrowaveDuration(minimum, sourceWatts, targetWatts))
		result.Max = FormatDuration(scaleMicrowaveDuration(maximum, sourceWatts, targetWatts))

		return result, result.Min != "" && result.Max != ""
	}

	return DurationExpression{}, false
}

// scaleMicrowaveDuration keeps energy constant in whole seconds, rounding half
// up. A result that rounds to nothing or overflows has no duration.
func scaleMicrowaveDuration(value time.Duration, sourceWatts, targetWatts int) time.Duration {
	seconds := new(big.Rat).SetFrac(
		new(big.Int).Mul(big.NewInt(int64(value/time.Second)), big.NewInt(int64(sourceWatts))),
		big.NewInt(int64(targetWatts)),
	)

	rounded := roundHalfUp(seconds)
	if rounded.Sign() <= 0 || !rounded.IsInt64() || rounded.Int64() > math.MaxInt64/int64(time.Second) {
		return 0
	}

	return time.Duration(rounded.Int64()) * time.Second
}

func sameDurationLength(left, right DurationExpression) bool {
	lengths := func(value DurationExpression) [3]time.Duration {
		var result [3]time.Duration
		for index, part := range []string{value.Value, value.Min, value.Max} {
			result[index], _ = ParseDuration(part)
		}

		return result
	}

	return lengths(left) == lengths(right)
}

// roundHalfUp rounds a nonnegative rational to the nearest integer, halves up.
func roundHalfUp(value *big.Rat) *big.Int {
	doubled := new(big.Int).Lsh(value.Num(), 1)
	doubled.Add(doubled, value.Denom())

	return doubled.Quo(doubled, new(big.Int).Lsh(value.Denom(), 1))
}
