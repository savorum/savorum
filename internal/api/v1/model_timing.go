package v1

import "github.com/savorum/savorum/internal/recipe"

// DurationExpression carries an exact value, a range, or opaque authored text.
type DurationExpression struct {
	Value       string `json:"value,omitempty" pattern:"^P(?:[0-9]+Y)?(?:[0-9]+M)?(?:[0-9]+W)?(?:[0-9]+D)?(?:T(?:[0-9]+H)?(?:[0-9]+M)?(?:[0-9]+S)?)?$" maxLength:"100"`
	Min         string `json:"min,omitempty" pattern:"^P(?:[0-9]+Y)?(?:[0-9]+M)?(?:[0-9]+W)?(?:[0-9]+D)?(?:T(?:[0-9]+H)?(?:[0-9]+M)?(?:[0-9]+S)?)?$" maxLength:"100"`
	Max         string `json:"max,omitempty" pattern:"^P(?:[0-9]+Y)?(?:[0-9]+M)?(?:[0-9]+W)?(?:[0-9]+D)?(?:T(?:[0-9]+H)?(?:[0-9]+M)?(?:[0-9]+S)?)?$" maxLength:"100"`
	Approximate bool   `json:"approximate,omitempty"`
	Text        string `json:"text,omitempty" maxLength:"1000" doc:"Opaque wording such as overnight; excludes a value or a range"`
	SourceText  string `json:"source_text,omitempty" maxLength:"1000"`
}

// Times carries authored summary values and any authored phase breakdown.
type Times struct {
	Prep       *DurationExpression `json:"prep,omitempty"`
	Cook       *DurationExpression `json:"cook,omitempty"`
	Additional *DurationExpression `json:"additional,omitempty"`
	Total      *DurationExpression `json:"total,omitempty"`
	Assertions []TimingAssertion   `json:"assertions,omitempty" maxItems:"50"`
}

// TimingAssertion describes an authored recipe timing.
type TimingAssertion struct {
	ID       string             `json:"id" maxLength:"255"`
	Kind     string             `json:"kind,omitempty" enum:"prep,soak,brine,marinate,cure,proof,ferment,chill,freeze,drain,cook,rest,cool,other" doc:"Absent when the source supports a duration but no defensible classification"`
	Label    string             `json:"label,omitempty" maxLength:"100" doc:"Required when kind is other; may retitle a named one"`
	Duration DurationExpression `json:"duration"`
	// Attention is what the recipe says about whether the cook is working. It
	// is not a display default and does not mean a timer should be offered.
	Attention  string               `json:"attention,omitempty" enum:"active,passive" doc:"Authored semantics; absent means the recipe does not say"`
	Note       string               `json:"note,omitempty" maxLength:"1000"`
	Microwave  *MicrowaveConditions `json:"microwave,omitempty"`
	Provenance string               `json:"provenance,omitempty" enum:"derived,supplemental" doc:"How Savorum came to hold this timing; not part of the portable recipe"`
}

// MicrowaveConditions carries authored microwave operating conditions for one timing.
type MicrowaveConditions struct {
	RatedOutputWatts int               `json:"rated_output_watts,omitempty" minimum:"1" maximum:"1000000"`
	Power            *MicrowavePower   `json:"power,omitempty"`
	ModeText         string            `json:"mode_text,omitempty" maxLength:"1000"`
	SourceText       string            `json:"source_text" minLength:"1" maxLength:"1000"`
	Restrictions     []string          `json:"restrictions,omitempty" maxItems:"100"`
	Choices          []MicrowaveChoice `json:"choices,omitempty" maxItems:"100"`
}

// MicrowavePower distinguishes selected watts, percentages, and opaque levels.
type MicrowavePower struct {
	Watts   int    `json:"watts,omitempty" minimum:"1" maximum:"1000000"`
	Percent string `json:"percent,omitempty" pattern:"^([1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Text    string `json:"text,omitempty" maxLength:"1000"`
}

// MicrowaveChoice is one source-authored power and duration alternative.
type MicrowaveChoice struct {
	Duration         DurationExpression `json:"duration"`
	RatedOutputWatts int                `json:"rated_output_watts,omitempty" minimum:"1" maximum:"1000000"`
	Power            *MicrowavePower    `json:"power,omitempty"`
	SourceText       string             `json:"source_text" minLength:"1" maxLength:"1000"`
}

// TimeSummary answers how much work a recipe is and how long it takes before
// it can be eaten. Every value is derived from the recipe and is read-only.
type TimeSummary struct {
	Prep         *DurationExpression `json:"prep,omitempty"`
	Cook         *DurationExpression `json:"cook,omitempty"`
	Active       *DurationExpression `json:"active,omitempty" doc:"Time the recipe needs the cook"`
	Elapsed      *DurationExpression `json:"elapsed,omitempty" doc:"Time from starting to being able to eat"`
	WrittenTotal *DurationExpression `json:"written_total,omitempty" doc:"An authored total the recipe itself contradicts, preserved but not presented as the elapsed time"`
}

func toDomainTimes(value *Times) *recipe.Times {
	if value == nil {
		return nil
	}

	return &recipe.Times{
		Prep:       toDomainDuration(value.Prep),
		Cook:       toDomainDuration(value.Cook),
		Additional: toDomainDuration(value.Additional),
		Total:      toDomainDuration(value.Total),
		Assertions: toDomainAssertions(value.Assertions),
	}
}

func fromDomainTimes(value *recipe.Times) *Times {
	if value == nil {
		return nil
	}

	return &Times{
		Prep:       fromDomainDuration(value.Prep),
		Cook:       fromDomainDuration(value.Cook),
		Additional: fromDomainDuration(value.Additional),
		Total:      fromDomainDuration(value.Total),
		Assertions: fromDomainAssertions(value.Assertions),
	}
}

func toDomainDuration(value *DurationExpression) *recipe.DurationExpression {
	if value == nil {
		return nil
	}

	expression := recipe.DurationExpression(*value)

	return &expression
}

func fromDomainDuration(value *recipe.DurationExpression) *DurationExpression {
	if value == nil {
		return nil
	}

	expression := DurationExpression(*value)

	return &expression
}

func toDomainAssertions(values []TimingAssertion) []recipe.TimingAssertion {
	if values == nil {
		return nil
	}

	result := make([]recipe.TimingAssertion, len(values))
	for index, value := range values {
		result[index] = recipe.TimingAssertion{
			ID: value.ID, Kind: recipe.TimingKind(value.Kind), Label: value.Label,
			Duration:  recipe.DurationExpression(value.Duration),
			Attention: recipe.Attention(value.Attention), Note: value.Note,
			Microwave:  toDomainMicrowave(value.Microwave),
			Provenance: recipe.TimingProvenance(value.Provenance),
		}
	}

	return result
}

func fromDomainAssertions(values []recipe.TimingAssertion) []TimingAssertion {
	if values == nil {
		return nil
	}

	result := make([]TimingAssertion, len(values))
	for index, value := range values {
		result[index] = TimingAssertion{
			ID: value.ID, Kind: string(value.Kind), Label: value.Label,
			Duration:  DurationExpression(value.Duration),
			Attention: string(value.Attention), Note: value.Note,
			Microwave:  fromDomainMicrowave(value.Microwave),
			Provenance: string(value.Provenance),
		}
	}

	return result
}

func toDomainMicrowave(value *MicrowaveConditions) *recipe.MicrowaveConditions {
	if value == nil {
		return nil
	}

	result := &recipe.MicrowaveConditions{RatedOutputWatts: value.RatedOutputWatts, Power: toDomainMicrowavePower(value.Power), ModeText: value.ModeText, SourceText: value.SourceText, Restrictions: append([]string(nil), value.Restrictions...)}
	for _, choice := range value.Choices {
		result.Choices = append(result.Choices, recipe.MicrowaveChoice{Duration: recipe.DurationExpression(choice.Duration), RatedOutputWatts: choice.RatedOutputWatts, Power: toDomainMicrowavePower(choice.Power), SourceText: choice.SourceText})
	}

	return result
}

func fromDomainMicrowave(value *recipe.MicrowaveConditions) *MicrowaveConditions {
	if value == nil {
		return nil
	}

	result := &MicrowaveConditions{RatedOutputWatts: value.RatedOutputWatts, Power: fromDomainMicrowavePower(value.Power), ModeText: value.ModeText, SourceText: value.SourceText, Restrictions: append([]string(nil), value.Restrictions...)}
	for _, choice := range value.Choices {
		result.Choices = append(result.Choices, MicrowaveChoice{Duration: DurationExpression(choice.Duration), RatedOutputWatts: choice.RatedOutputWatts, Power: fromDomainMicrowavePower(choice.Power), SourceText: choice.SourceText})
	}

	return result
}

func toDomainMicrowavePower(value *MicrowavePower) *recipe.MicrowavePower {
	if value == nil {
		return nil
	}

	return &recipe.MicrowavePower{Watts: value.Watts, Percent: value.Percent, Text: value.Text}
}

func fromDomainMicrowavePower(value *recipe.MicrowavePower) *MicrowavePower {
	if value == nil {
		return nil
	}

	return &MicrowavePower{Watts: value.Watts, Percent: value.Percent, Text: value.Text}
}
