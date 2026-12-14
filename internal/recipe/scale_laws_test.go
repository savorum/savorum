package recipe_test

import (
	"math/big"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
	"pgregory.net/rapid"
)

func genPosRat(t *rapid.T, label string) *big.Rat {
	num := rapid.Int64Range(1, 500).Draw(t, label+"_num")
	den := rapid.Int64Range(1, 500).Draw(t, label+"_den")

	return big.NewRat(num, den)
}

func genSimpleAmount(t *rapid.T, label string) recipe.Amount {
	approx := rapid.Bool().Draw(t, label+"_approx")
	if rapid.Bool().Draw(t, label+"_is_range") {
		a := genPosRat(t, label+"_a")

		b := genPosRat(t, label+"_b")
		if a.Cmp(b) > 0 {
			a, b = b, a
		}

		lo := recipe.Rational(a.RatString())
		hi := recipe.Rational(b.RatString())

		return recipe.Amount{Min: &lo, Max: &hi, Approximate: approx}
	}

	v := recipe.Rational(genPosRat(t, label+"_v").RatString())

	return recipe.Amount{Value: &v, Approximate: approx}
}

func genQuantity(t *rapid.T) recipe.Quantity {
	kind := rapid.SampledFrom([]recipe.QuantityKind{
		recipe.QuantitySimple,
		recipe.QuantitySum,
		recipe.QuantityAlternatives,
		recipe.QuantityOpaque,
	}).Draw(t, "kind")

	switch kind {
	case recipe.QuantityOpaque:
		return recipe.Quantity{Kind: recipe.QuantityOpaque, Text: "a generous pinch"}
	case recipe.QuantitySimple:
		amt := genSimpleAmount(t, "simple")
		return recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &amt, Unit: "mass.gram"}
	case recipe.QuantitySum:
		return recipe.Quantity{
			Kind: recipe.QuantitySum,
			Terms: []recipe.SimpleQuantity{
				{Kind: recipe.QuantitySimple, Amount: genSimpleAmount(t, "t0"), Unit: "volume.tablespoon.us.customary"},
				{Kind: recipe.QuantitySimple, Amount: genSimpleAmount(t, "t1"), Unit: "volume.teaspoon.us.customary"},
			},
		}
	case recipe.QuantityAlternatives:
		a0 := genSimpleAmount(t, "o0")
		a1 := genSimpleAmount(t, "o1")

		return recipe.Quantity{
			Kind: recipe.QuantityAlternatives,
			Options: []recipe.AlternativeOption{
				{Kind: recipe.QuantitySimple, Amount: &a0, Unit: "volume.cup.us.customary"},
				{Kind: recipe.QuantitySimple, Amount: &a1, Unit: "mass.gram"},
			},
		}
	default:
		return recipe.Quantity{Kind: recipe.QuantityOpaque, Text: "a generous pinch"}
	}
}

func TestLaws13To17QuantityScaling(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		q := genQuantity(t)
		s := genPosRat(t, "s")
		u := genPosRat(t, "u")

		// Law 13: scaling by 1 changes nothing.
		same, err := q.Scaled(big.NewRat(1, 1))
		if err != nil {
			t.Fatalf("scale by 1 failed: %v", err)
		}

		assertQuantityEqual(t, same, q)

		// Law 14: scaling by s then u equals scaling by s*u.
		qs, err := q.Scaled(s)
		if err != nil {
			t.Fatalf("scale by s failed: %v", err)
		}

		qsu, err := qs.Scaled(u)
		if err != nil {
			t.Fatalf("scale by u failed: %v", err)
		}

		direct, err := q.Scaled(new(big.Rat).Mul(s, u))
		if err != nil {
			t.Fatalf("scale by s*u failed: %v", err)
		}

		assertQuantityEqual(t, qsu, direct)

		// Law 15 & 16: kind, units, term/option counts, approximate flag, and opaque text preserved.
		if qs.Kind != q.Kind || qs.Unit != q.Unit || qs.Text != q.Text ||
			len(qs.Terms) != len(q.Terms) || len(qs.Options) != len(q.Options) {
			t.Fatalf("structure changed: %#v -> %#v", q, qs)
		}

		// Law 17: positive factor preserves range endpoint order.
		if qs.Kind == recipe.QuantitySimple && qs.Amount != nil && qs.Amount.Min != nil && qs.Amount.Max != nil {
			cmp, err := qs.Amount.Min.Cmp(*qs.Amount.Max)
			if err != nil || cmp > 0 {
				t.Fatalf("range inverted: %s > %s (%v)", *qs.Amount.Min, *qs.Amount.Max, err)
			}
		}

		// Non-positive factors are rejected for non-opaque quantities.
		if q.Kind != recipe.QuantityOpaque {
			if _, err := q.Scaled(big.NewRat(0, 1)); err == nil {
				t.Fatal("expected error scaling by 0")
			}

			if _, err := q.Scaled(big.NewRat(-1, 2)); err == nil {
				t.Fatal("expected error scaling by negative factor")
			}
		}
	})
}

func assertQuantityEqual(t *rapid.T, got, want recipe.Quantity) {
	t.Helper()

	if got.Kind != want.Kind || got.Unit != want.Unit || got.Text != want.Text {
		t.Fatalf("quantity mismatch: got %#v, want %#v", got, want)
	}

	if (got.Amount == nil) != (want.Amount == nil) {
		t.Fatalf("amount nilness mismatch: got %#v, want %#v", got.Amount, want.Amount)
	}

	if got.Amount != nil {
		assertAmountEqual(t, *got.Amount, *want.Amount)
	}

	if len(got.Terms) != len(want.Terms) {
		t.Fatalf("terms len = %d, want %d", len(got.Terms), len(want.Terms))
	}

	for i := range got.Terms {
		if got.Terms[i].Unit != want.Terms[i].Unit {
			t.Fatalf("term[%d] unit = %q, want %q", i, got.Terms[i].Unit, want.Terms[i].Unit)
		}

		assertAmountEqual(t, got.Terms[i].Amount, want.Terms[i].Amount)
	}

	if len(got.Options) != len(want.Options) {
		t.Fatalf("options len = %d, want %d", len(got.Options), len(want.Options))
	}

	for i := range got.Options {
		if got.Options[i].Unit != want.Options[i].Unit {
			t.Fatalf("option[%d] unit = %q, want %q", i, got.Options[i].Unit, want.Options[i].Unit)
		}

		if (got.Options[i].Amount == nil) != (want.Options[i].Amount == nil) {
			t.Fatalf("option[%d] amount nilness mismatch: got %#v, want %#v", i, got.Options[i].Amount, want.Options[i].Amount)
		}

		if got.Options[i].Amount != nil {
			assertAmountEqual(t, *got.Options[i].Amount, *want.Options[i].Amount)
		}
	}
}

func assertAmountEqual(t *rapid.T, got, want recipe.Amount) {
	t.Helper()

	if got.Approximate != want.Approximate {
		t.Fatalf("approximate = %v, want %v", got.Approximate, want.Approximate)
	}

	eqPtr := func(a, b *recipe.Rational) bool {
		if a == nil && b == nil {
			return true
		}

		if a == nil || b == nil {
			return false
		}

		return *a == *b
	}

	if !eqPtr(got.Value, want.Value) || !eqPtr(got.Min, want.Min) || !eqPtr(got.Max, want.Max) {
		t.Fatalf("amount = %#v, want %#v", got, want)
	}
}
