package v1

import "github.com/savorum/savorum/internal/recipe"

// Amount is an exact rational value or rational range.
type Amount struct {
	Value       *recipe.Rational `json:"value,omitempty" pattern:"^(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Min         *recipe.Rational `json:"min,omitempty" pattern:"^(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Max         *recipe.Rational `json:"max,omitempty" pattern:"^(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Approximate bool             `json:"approximate,omitempty"`
}

// TemperatureAmount represents the numeric part of a temperature.
type TemperatureAmount struct {
	Value       *recipe.Rational `json:"value,omitempty" pattern:"^-?(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Min         *recipe.Rational `json:"min,omitempty" pattern:"^-?(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Max         *recipe.Rational `json:"max,omitempty" pattern:"^-?(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Approximate bool             `json:"approximate,omitempty"`
}

// Temperature describes an authored temperature and its purpose.
type Temperature struct {
	Amount     TemperatureAmount          `json:"amount,omitzero"`
	Unit       string                     `json:"unit,omitempty" pattern:"^[a-z][a-z0-9]*(\\.[a-z][a-z0-9]*)+$" maxLength:"255"`
	Text       string                     `json:"text,omitempty" maxLength:"1000"`
	Purpose    *recipe.TemperaturePurpose `json:"purpose,omitempty"`
	Note       string                     `json:"note,omitempty" maxLength:"1000"`
	SourceText string                     `json:"source_text,omitempty" maxLength:"1000"`
}

// Reconciliation compares omitted and empty quantity lists as nil.
func inputQuantity(value *recipe.Quantity) *recipe.Quantity {
	if value == nil {
		return nil
	}

	quantity := *value
	quantity.Terms = append([]recipe.SimpleQuantity(nil), value.Terms...)

	quantity.Options = append([]recipe.AlternativeOption(nil), value.Options...)
	for i := range quantity.Options {
		quantity.Options[i].Terms = append([]recipe.SimpleQuantity(nil), quantity.Options[i].Terms...)
	}

	return &quantity
}

func inputNormalization(value *recipe.Normalization) *recipe.Normalization {
	if value == nil {
		return nil
	}

	result := *value
	result.Warnings = append([]string(nil), value.Warnings...)

	return &result
}

func toDomainTemperature(value Temperature) recipe.Temperature {
	return recipe.Temperature{Amount: recipe.Amount(value.Amount), Unit: value.Unit, Text: value.Text, Purpose: value.Purpose, Note: value.Note, SourceText: value.SourceText}
}

func fromDomainTemperature(value recipe.Temperature) Temperature {
	return Temperature{Amount: TemperatureAmount(value.Amount), Unit: value.Unit, Text: value.Text, Purpose: value.Purpose, Note: value.Note, SourceText: value.SourceText}
}
