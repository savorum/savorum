package typst

import (
	"errors"
	"testing"

	"github.com/savorum/savorum/internal/print"
)

func TestBundledFontsCoverEmojiSequencesAndRecipeSymbols(t *testing.T) {
	bundle, err := loadBundle()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := bundle.fontsFor("🥣 🍞 🌶️ 👩🏽‍🍳 ☑ ☐ ⏲ → ⅓ − °C"); err != nil {
		t.Fatal(err)
	}

	if _, err := bundle.fontsFor("\U000f0000"); !errors.Is(err, print.ErrUnsupportedCharacters) {
		t.Fatalf("unsupported glyph: %v", err)
	}
}
