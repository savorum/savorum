package units_test

import (
	"errors"
	"math/big"
	"slices"
	"sort"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
	"pgregory.net/rapid"
)

func unitsByDimension() (map[recipe.Dimension][]string, []string) {
	catalog := units.DefaultCatalog()
	byDim := map[recipe.Dimension][]string{}

	var nonPhysical []string

	for _, e := range catalog.Entries() {
		u := e.Unit
		if u.Kind == recipe.UnitPhysical {
			byDim[u.Dimension] = append(byDim[u.Dimension], u.ID)
		} else {
			nonPhysical = append(nonPhysical, u.ID)
		}
	}

	for dim := range byDim {
		sort.Strings(byDim[dim])
	}

	sort.Strings(nonPhysical)

	return byDim, nonPhysical
}

func TestLaws05To11And18UnitConversion(t *testing.T) {
	t.Parallel()

	catalog := units.DefaultCatalog()
	byDim, nonPhysical := unitsByDimension()
	dims := make([]recipe.Dimension, 0, len(byDim))
	nonTempDims := make([]recipe.Dimension, 0, len(byDim))

	for dim := range byDim {
		dims = append(dims, dim)
		if dim != recipe.DimensionTemperature {
			nonTempDims = append(nonTempDims, dim)
		}
	}

	slices.Sort(dims)
	slices.Sort(nonTempDims)

	rapid.Check(t, func(t *rapid.T) {
		dim := rapid.SampledFrom(dims).Draw(t, "dim")
		members := byDim[dim]
		a := rapid.SampledFrom(members).Draw(t, "a")
		b := rapid.SampledFrom(members).Draw(t, "b")
		c := rapid.SampledFrom(members).Draw(t, "c")

		num := rapid.Int64Range(0, 10_000).Draw(t, "num")
		den := rapid.Int64Range(1, 10_000).Draw(t, "den")
		val := big.NewRat(num, den)
		rat := recipe.Rational(val.RatString())

		// Law 5: converting a unit to itself returns the same value and is exact.
		self, err := catalog.Convert(rat, a, a)
		if err != nil {
			t.Fatalf("self-convert %s failed: %v", a, err)
		}

		if self.Rat().Cmp(val) != 0 || !self.Exact() {
			t.Fatalf("self-convert %s(%s) = %s exact=%v", a, rat, self.Rat().RatString(), self.Exact())
		}

		// Law 6: a -> b -> a returns original value exactly.
		ab, err := catalog.Convert(rat, a, b)
		if err != nil {
			t.Fatalf("convert %s->%s failed: %v", a, b, err)
		}

		aba, err := catalog.Convert(recipe.Rational(ab.Rat().RatString()), b, a)
		if err != nil {
			t.Fatalf("convert %s->%s failed: %v", b, a, err)
		}

		if aba.Rat().Cmp(val) != 0 {
			t.Fatalf("round-trip %s->%s->%s: got %s, want %s", a, b, a, aba.Rat().RatString(), val.RatString())
		}

		// Law 7 & 11: transitivity and exactness monotonicity.
		bc, err := catalog.Convert(recipe.Rational(ab.Rat().RatString()), b, c)
		if err != nil {
			t.Fatalf("convert %s->%s failed: %v", b, c, err)
		}

		ac, err := catalog.Convert(rat, a, c)
		if err != nil {
			t.Fatalf("convert %s->%s failed: %v", a, c, err)
		}

		if bc.Rat().Cmp(ac.Rat()) != 0 {
			t.Fatalf("transitivity %s->%s->%s != %s->%s", a, b, c, a, c)
		}

		if !ac.Exact() && (ab.Exact() && bc.Exact()) {
			t.Fatalf("intermediate conversion %s->%s->%s was more exact than direct %s->%s", a, b, c, a, c)
		}

		// Law 10: range endpoint order preserved.
		num2 := rapid.Int64Range(0, 10_000).Draw(t, "num2")
		den2 := rapid.Int64Range(1, 10_000).Draw(t, "den2")
		val2 := big.NewRat(num2, den2)

		lo, hi := val, val2
		if lo.Cmp(hi) > 0 {
			lo, hi = hi, lo
		}

		clo, err := catalog.Convert(recipe.Rational(lo.RatString()), a, b)
		if err != nil {
			t.Fatal(err)
		}

		chi, err := catalog.Convert(recipe.Rational(hi.RatString()), a, b)
		if err != nil {
			t.Fatal(err)
		}

		if clo.Rat().Cmp(chi.Rat()) > 0 {
			t.Fatalf("range order inverted for %s->%s", a, b)
		}
	})

	// Law 8, 9, 18: rejection of incompatible/nonphysical/negative non-temp, linearity, scaling commutativity.
	rapid.Check(t, func(t *rapid.T) {
		dim := rapid.SampledFrom(nonTempDims).Draw(t, "dim")
		members := byDim[dim]
		a := rapid.SampledFrom(members).Draw(t, "a")
		b := rapid.SampledFrom(members).Draw(t, "b")

		x := big.NewRat(rapid.Int64Range(0, 1000).Draw(t, "xnum"), rapid.Int64Range(1, 1000).Draw(t, "xden"))
		k := big.NewRat(rapid.Int64Range(1, 100).Draw(t, "knum"), rapid.Int64Range(1, 100).Draw(t, "kden"))

		cx, err := catalog.Convert(recipe.Rational(x.RatString()), a, b)
		if err != nil {
			t.Fatal(err)
		}

		kx := new(big.Rat).Mul(k, x)

		ckx, err := catalog.Convert(recipe.Rational(kx.RatString()), a, b)
		if err != nil {
			t.Fatal(err)
		}

		if ckx.Rat().Cmp(new(big.Rat).Mul(k, cx.Rat())) != 0 {
			t.Fatalf("linearity/commutativity failed for %s->%s", a, b)
		}

		// Negative non-temperature amount must be rejected.
		neg := new(big.Rat).Neg(k)
		if _, err := catalog.Convert(recipe.Rational(neg.RatString()), a, b); !errors.Is(err, units.ErrNegativeAmount) {
			t.Fatalf("expected ErrNegativeAmount for %s, got %v", neg.RatString(), err)
		}

		// Nonphysical unit must be rejected.
		np := rapid.SampledFrom(nonPhysical).Draw(t, "nonphysical")
		if _, err := catalog.Convert("1", np, a); !errors.Is(err, units.ErrNotPhysical) {
			t.Fatalf("expected ErrNotPhysical for %s->%s, got %v", np, a, err)
		}

		// Cross-dimension conversion must be rejected.
		if _, err := catalog.Convert("1", a, "temperature.celsius"); !errors.Is(err, units.ErrDimensionMismatch) {
			t.Fatalf("expected ErrDimensionMismatch for %s->temperature.celsius, got %v", a, err)
		}
	})
}
