package typst

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/savorum/savorum/internal/print"
	"golang.org/x/image/font/sfnt"
)

type fontFace struct {
	family string
	font   *sfnt.Font
}

// Keep every primary face and the complete families needed for fallback.
// Requiring primary coverage in every face preserves bold and italic text.
func (b bundle) fontsFor(text string) ([][]byte, error) {
	families := map[string]bool{"SourceSans3": true, "SourceSerif4": true}
	seen := map[rune]bool{}

	var (
		scratch sfnt.Buffer
		missing []rune
	)

	for _, character := range text {
		if seen[character] || strings.ContainsRune(" \n\r\t", character) || unicode.Is(unicode.Cf, character) || unicode.Is(unicode.Variation_Selector, character) {
			continue
		}

		seen[character] = true

		covered, err := b.selectFamilies(character, &scratch, families)
		if err != nil {
			return nil, err
		}

		if !covered {
			missing = append(missing, character)
		}
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("%w: %s", print.ErrUnsupportedCharacters, describeRunes(missing))
	}

	fonts := make([][]byte, 0, len(b.fonts))
	for index, face := range b.faces {
		if families[face.family] {
			fonts = append(fonts, b.fonts[index])
		}
	}

	return fonts, nil
}

func (b bundle) selectFamilies(character rune, scratch *sfnt.Buffer, families map[string]bool) (bool, error) {
	primary := true
	covered := false

	for _, face := range b.faces {
		if !strings.HasPrefix(face.family, "Source") {
			continue
		}

		glyph, err := face.font.GlyphIndex(scratch, character)
		if err != nil {
			return false, fmt.Errorf("%w: read primary font glyph: %w", print.ErrRenderFailed, err)
		}

		primary = primary && glyph != 0
		covered = covered || glyph != 0
	}

	if primary {
		return true, nil
	}

	for _, face := range b.faces {
		if strings.HasPrefix(face.family, "Source") {
			continue
		}

		glyph, err := face.font.GlyphIndex(scratch, character)
		if err != nil {
			return false, fmt.Errorf("%w: read fallback font glyph: %w", print.ErrRenderFailed, err)
		}

		if glyph != 0 {
			families[face.family] = true
			covered = true
		}
	}

	return covered, nil
}
