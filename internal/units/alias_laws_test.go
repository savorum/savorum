package units_test

import (
	"testing"

	"github.com/savorum/savorum/internal/units"
	"golang.org/x/text/unicode/norm"
	"pgregory.net/rapid"
)

func TestLaws20To24AliasesAndLocaleLookup(t *testing.T) {
	t.Parallel()

	catalog := units.DefaultCatalog()

	// Law 20 & 21: NFC & case-folding equivalence without NFKC collapse, and idempotence.
	composed := "x\u00edcara"
	decomposed := norm.NFD.String(composed)

	idC, resC := catalog.ResolveAlias(composed, "pt-BR")

	idD, resD := catalog.ResolveAlias(decomposed, "pt-BR")
	if idC != idD || resC != resD || resC != units.AliasResolved {
		t.Fatalf("NFC/NFD mismatch: %q/%v vs %q/%v", idC, resC, idD, resD)
	}

	if d1, ok1 := catalog.DescribeAlias("TBSP."); !ok1 {
		t.Fatal("TBSP. not recognized")
	} else if d2, ok2 := catalog.DescribeAlias(d1.NormalizedForm); !ok2 || d1.NormalizedForm != d2.NormalizedForm {
		t.Fatalf("normalization not idempotent: %q -> %q", d1.NormalizedForm, d2.NormalizedForm)
	}

	// Compatibility-equivalent U+2113 (ℓ) must not collapse via NFKC to "l".
	if id, res := catalog.ResolveAlias("\u2113", "en-US"); res == units.AliasResolved && id == "volume.liter" {
		t.Fatal("U+2113 unexpectedly collapsed to ASCII l via NFKC")
	}

	// Law 22: Norwegian "no" does not substitute "nb", while "nb-NO" truncates to "nb".
	if id, res := catalog.ResolveAlias("dl", "no"); id != "" || res != units.AliasUnknown {
		t.Fatalf("no substituted nb: %q/%v", id, res)
	}

	if id, res := catalog.ResolveAlias("dl", "nb-NO"); id != "volume.deciliter" || res != units.AliasResolved {
		t.Fatalf("nb-NO failed to truncate to nb: %q/%v", id, res)
	}

	// Law 23 & 24: first matching level wins; multi-match at winning level stays ambiguous.
	rapid.Check(t, func(t *rapid.T) {
		ext := rapid.SampledFrom([]string{"", "-u-nu-latn", "-x-private"}).Draw(t, "ext")

		id, res := catalog.ResolveAlias("cup", "en-US"+ext)
		if id != "volume.cup.us.customary" || res != units.AliasResolved {
			t.Fatalf("cup in en-US%s = %q/%v", ext, id, res)
		}

		// Bare "cup" in generic "en" has no single answer and stays ambiguous/unknown.
		if id, res := catalog.ResolveAlias("cup", "en"+ext); res == units.AliasResolved {
			t.Fatalf("cup in en%s unexpectedly resolved to %q", ext, id)
		}
	})
}
