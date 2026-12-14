package recipe_test

import (
	"fmt"
	"math"
	"math/big"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
	"pgregory.net/rapid"
)

func genSignedRat(t *rapid.T) *big.Rat {
	num := rapid.Int64Range(-100_000, 100_000).Draw(t, "num")
	den := rapid.Int64Range(1, 100_000).Draw(t, "den")

	return big.NewRat(num, den)
}

func TestLaw01RationalFormatParseRoundTrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		val := genSignedRat(t)
		text := val.RatString()

		parsed, err := recipe.ParseSignedRational(text)
		if err != nil {
			t.Fatalf("ParseSignedRational(%q) failed: %v", text, err)
		}

		if parsed.String() != text {
			t.Fatalf("String() = %q, want %q", parsed.String(), text)
		}

		got, err := parsed.Rat()
		if err != nil || got.Cmp(val) != 0 {
			t.Fatalf("Rat() = %v (%v), want %v", got, err, val)
		}
	})
}

func TestLaw02RationalCanonicalValidation(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		num := rapid.Uint64Range(1, 1000).Draw(t, "num")
		den := rapid.Uint64Range(1, 1000).Draw(t, "den")
		factor := rapid.Uint64Range(2, 20).Draw(t, "factor")

		// Unreduced fraction must be rejected.
		if _, err := recipe.ParseRational(fmt.Sprintf("%d/%d", num*factor, den*factor)); err == nil {
			t.Fatalf("accepted unreduced fraction %d/%d", num*factor, den*factor)
		}

		// Denominator 1 must be rejected.
		if _, err := recipe.ParseRational(fmt.Sprintf("%d/1", num)); err == nil {
			t.Fatalf("accepted denominator 1 for %d/1", num)
		}

		// Negative zero must be rejected.
		if _, err := recipe.ParseSignedRational("-0"); err == nil {
			t.Fatal("accepted -0")
		}

		// Values exceeding uint64 max must be rejected.
		over := new(big.Int).Add(new(big.Int).SetUint64(math.MaxUint64), big.NewInt(1))
		if _, err := recipe.ParseRational(over.String()); err == nil {
			t.Fatalf("accepted uint64 overflow %s", over.String())
		}
	})
}

func TestLaw03RationalTotalOrder(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		a := genSignedRat(t)
		b := genSignedRat(t)
		c := genSignedRat(t)

		ra, err := recipe.ParseSignedRational(a.RatString())
		if err != nil {
			t.Fatal(err)
		}

		rb, err := recipe.ParseSignedRational(b.RatString())
		if err != nil {
			t.Fatal(err)
		}

		rc, err := recipe.ParseSignedRational(c.RatString())
		if err != nil {
			t.Fatal(err)
		}

		cmpAB, err := ra.Cmp(rb)
		if err != nil {
			t.Fatal(err)
		}

		if cmpAB != a.Cmp(b) {
			t.Fatalf("Cmp(%s, %s) = %d, want %d", ra, rb, cmpAB, a.Cmp(b))
		}

		cmpBC, err := rb.Cmp(rc)
		if err != nil {
			t.Fatal(err)
		}

		cmpAC, err := ra.Cmp(rc)
		if err != nil {
			t.Fatal(err)
		}

		if cmpAB <= 0 && cmpBC <= 0 && cmpAC > 0 {
			t.Fatalf("transitivity violated for %s, %s, %s", ra, rb, rc)
		}
	})
}

func TestLaw04ScaledAmountStaysWithinUint64Bound(t *testing.T) {
	t.Parallel()

	bigVal := recipe.Rational(new(big.Int).SetUint64(math.MaxUint64).String())
	amt := recipe.Amount{Value: &bigVal}

	if _, err := amt.Scaled(big.NewRat(2, 1)); err == nil {
		t.Fatal("expected uint64 overflow error when scaling MaxUint64 by 2")
	}
}
