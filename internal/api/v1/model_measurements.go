package v1

import "github.com/savorum/savorum/internal/recipe"

// Quantity is a simple, summed, alternative, or opaque authored amount.
type Quantity struct {
	Kind    string              `json:"kind" enum:"simple,sum,alternatives,opaque"`
	Amount  *Amount             `json:"amount,omitempty"`
	Unit    string              `json:"unit,omitempty" pattern:"^[a-z][a-z0-9]*(\\.[a-z][a-z0-9]*)+$" maxLength:"255"`
	Terms   []SimpleQuantity    `json:"terms,omitempty" maxItems:"100"`
	Options []AlternativeOption `json:"options,omitempty" maxItems:"100"`
	Text    string              `json:"text,omitempty" maxLength:"1000"`
}

// SimpleQuantity is one amount and optional unit.
type SimpleQuantity struct {
	Kind   string `json:"kind" enum:"simple"`
	Amount Amount `json:"amount"`
	Unit   string `json:"unit,omitempty" pattern:"^[a-z][a-z0-9]*(\\.[a-z][a-z0-9]*)+$" maxLength:"255"`
}

// AlternativeOption describes one alternative ingredient option.
type AlternativeOption struct {
	Kind   string           `json:"kind" enum:"simple,sum"`
	Amount *Amount          `json:"amount,omitempty"`
	Unit   string           `json:"unit,omitempty" pattern:"^[a-z][a-z0-9]*(\\.[a-z][a-z0-9]*)+$" maxLength:"255"`
	Terms  []SimpleQuantity `json:"terms,omitempty" maxItems:"100"`
}

// Amount is an exact rational value or rational range.
type Amount struct {
	Value       *string `json:"value,omitempty" pattern:"^(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Min         *string `json:"min,omitempty" pattern:"^(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Max         *string `json:"max,omitempty" pattern:"^(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Approximate bool    `json:"approximate,omitempty"`
}

// TemperatureAmount represents the numeric part of a temperature.
type TemperatureAmount struct {
	Value       *string `json:"value,omitempty" pattern:"^-?(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Min         *string `json:"min,omitempty" pattern:"^-?(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Max         *string `json:"max,omitempty" pattern:"^-?(0|[1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Approximate bool    `json:"approximate,omitempty"`
}

// Temperature describes an authored temperature and its purpose.
type Temperature struct {
	Amount     TemperatureAmount   `json:"amount,omitzero"`
	Unit       string              `json:"unit,omitempty" pattern:"^[a-z][a-z0-9]*(\\.[a-z][a-z0-9]*)+$" maxLength:"255"`
	Text       string              `json:"text,omitempty" maxLength:"1000"`
	Purpose    *TemperaturePurpose `json:"purpose,omitempty"`
	Note       string              `json:"note,omitempty" maxLength:"1000"`
	SourceText string              `json:"source_text,omitempty" maxLength:"1000"`
}

// TemperaturePurpose describes why a temperature is specified.
type TemperaturePurpose struct {
	Kind  string `json:"kind" enum:"oven,internal,oil,water,surface,other"`
	Label string `json:"label,omitempty" maxLength:"1000"`
}

func toDomainQuantity(value *Quantity) *recipe.Quantity {
	if value == nil {
		return nil
	}

	result := &recipe.Quantity{Kind: recipe.QuantityKind(value.Kind), Amount: toDomainAmount(value.Amount), Unit: value.Unit, Text: value.Text}

	if len(value.Terms) > 0 {
		result.Terms = make([]recipe.SimpleQuantity, len(value.Terms))
	}

	for index := range value.Terms {
		result.Terms[index] = *toDomainSimpleQuantity(&value.Terms[index])
	}

	if len(value.Options) > 0 {
		result.Options = make([]recipe.AlternativeOption, len(value.Options))
	}

	for index := range value.Options {
		result.Options[index] = *toDomainAlternativeOption(&value.Options[index])
	}

	return result
}

func fromDomainQuantity(value *recipe.Quantity) *Quantity {
	if value == nil {
		return nil
	}

	result := &Quantity{Kind: string(value.Kind), Amount: fromDomainAmount(value.Amount), Unit: value.Unit, Text: value.Text}

	result.Terms = make([]SimpleQuantity, len(value.Terms))
	for index := range value.Terms {
		result.Terms[index] = *fromDomainSimpleQuantity(&value.Terms[index])
	}

	result.Options = make([]AlternativeOption, len(value.Options))
	for index := range value.Options {
		result.Options[index] = *fromDomainAlternativeOption(&value.Options[index])
	}

	return result
}

func toDomainAlternativeOption(value *AlternativeOption) *recipe.AlternativeOption {
	if value == nil {
		return nil
	}

	result := &recipe.AlternativeOption{Kind: recipe.QuantityKind(value.Kind), Amount: toDomainAmount(value.Amount), Unit: value.Unit}

	if len(value.Terms) > 0 {
		result.Terms = make([]recipe.SimpleQuantity, len(value.Terms))
	}

	for index := range value.Terms {
		result.Terms[index] = *toDomainSimpleQuantity(&value.Terms[index])
	}

	return result
}

func fromDomainAlternativeOption(value *recipe.AlternativeOption) *AlternativeOption {
	if value == nil {
		return nil
	}

	result := &AlternativeOption{Kind: string(value.Kind), Amount: fromDomainAmount(value.Amount), Unit: value.Unit}

	result.Terms = make([]SimpleQuantity, len(value.Terms))
	for index := range value.Terms {
		result.Terms[index] = *fromDomainSimpleQuantity(&value.Terms[index])
	}

	return result
}

func toDomainSimpleQuantity(value *SimpleQuantity) *recipe.SimpleQuantity {
	if value == nil {
		return nil
	}

	return &recipe.SimpleQuantity{Kind: recipe.QuantityKind(value.Kind), Amount: *toDomainAmount(&value.Amount), Unit: value.Unit}
}

func fromDomainSimpleQuantity(value *recipe.SimpleQuantity) *SimpleQuantity {
	if value == nil {
		return nil
	}

	return &SimpleQuantity{Kind: string(value.Kind), Amount: *fromDomainAmount(&value.Amount), Unit: value.Unit}
}

func toDomainAmount(value *Amount) *recipe.Amount {
	if value == nil {
		return nil
	}

	return &recipe.Amount{Value: toDomainRational(value.Value), Min: toDomainRational(value.Min), Max: toDomainRational(value.Max), Approximate: value.Approximate}
}

func fromDomainAmount(value *recipe.Amount) *Amount {
	if value == nil {
		return nil
	}

	return &Amount{Value: fromDomainRational(value.Value), Min: fromDomainRational(value.Min), Max: fromDomainRational(value.Max), Approximate: value.Approximate}
}

func toDomainRational(value *string) *recipe.Rational {
	if value == nil {
		return nil
	}

	converted := recipe.Rational(*value)

	return &converted
}

func fromDomainRational(value *recipe.Rational) *string {
	if value == nil {
		return nil
	}

	converted := value.String()

	return &converted
}

func toDomainTemperature(value *Temperature) *recipe.Temperature {
	if value == nil {
		return nil
	}

	var purpose *recipe.TemperaturePurpose
	if value.Purpose != nil {
		purpose = &recipe.TemperaturePurpose{Kind: recipe.TemperaturePurposeKind(value.Purpose.Kind), Label: value.Purpose.Label}
	}

	return &recipe.Temperature{Amount: toDomainTemperatureAmount(value.Amount), Unit: value.Unit, Text: value.Text, Purpose: purpose, Note: value.Note, SourceText: value.SourceText}
}

func fromDomainTemperature(value *recipe.Temperature) *Temperature {
	if value == nil {
		return nil
	}

	var purpose *TemperaturePurpose
	if value.Purpose != nil {
		purpose = &TemperaturePurpose{Kind: string(value.Purpose.Kind), Label: value.Purpose.Label}
	}

	return &Temperature{Amount: fromDomainTemperatureAmount(value.Amount), Unit: value.Unit, Text: value.Text, Purpose: purpose, Note: value.Note, SourceText: value.SourceText}
}

func toDomainTemperatureAmount(value TemperatureAmount) recipe.Amount {
	return recipe.Amount{Value: toDomainRational(value.Value), Min: toDomainRational(value.Min), Max: toDomainRational(value.Max), Approximate: value.Approximate}
}

func fromDomainTemperatureAmount(value recipe.Amount) TemperatureAmount {
	return TemperatureAmount{Value: fromDomainRational(value.Value), Min: fromDomainRational(value.Min), Max: fromDomainRational(value.Max), Approximate: value.Approximate}
}

func toDomainTemperatures(values []Temperature) []recipe.Temperature {
	result := make([]recipe.Temperature, len(values))
	for index := range values {
		result[index] = *toDomainTemperature(&values[index])
	}

	return result
}

func fromDomainTemperatures(values []recipe.Temperature) []Temperature {
	result := make([]Temperature, len(values))
	for index := range values {
		result[index] = *fromDomainTemperature(&values[index])
	}

	return result
}
