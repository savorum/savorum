package print

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"testing"

	"github.com/savorum/savorum/internal/assets"
)

type coverOpener map[assets.ID][]byte

func (o coverOpener) Open(_ context.Context, id assets.ID) (assets.Blob, io.ReadCloser, error) {
	body, found := o[id]
	if !found {
		return assets.Blob{}, nil, assets.ErrNotFound
	}

	return assets.Blob{ID: id, Size: int64(len(body))}, io.NopCloser(bytes.NewReader(body)), nil
}

func coverImage(t *testing.T, width, height int) []byte {
	t.Helper()

	picture := image.NewGray(image.Rect(0, 0, width, height))
	for index := range picture.Pix {
		picture.Pix[index] = uint8(index % 251)
	}

	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}

	return out.Bytes()
}

func TestACoverFillsThePageOnlyAtPrintResolutionAndWithinItsBleed(t *testing.T) {
	letter := coverPage{width: 8.5, height: 11, bleed: coverBleed(SizeLetter)}
	a4 := coverPage{width: 210 / 25.4, height: 297 / 25.4, bleed: coverBleed(SizeA4)}

	for name, test := range map[string]struct {
		page          coverPage
		width, height int
		want          image.Rectangle
	}{
		"Letter artwork with bleed, trimmed to the page": {letter, 2625, 3375, image.Rect(37, 37, 2587, 3337)},
		"Letter artwork beyond its bleed":                {letter, 2700, 3375, image.Rectangle{}},
		"Letter artwork at trim size":                    {letter, 2550, 3300, image.Rect(0, 0, 2550, 3300)},
		"Letter artwork at 600 ppi":                      {letter, 5250, 6750, image.Rect(75, 75, 5175, 6675)},
		"A4 artwork with 3 mm bleed":                     {a4, 2552, 3579, image.Rect(36, 35, 2516, 3543)},
		"A4 artwork at trim size":                        {a4, 2480, 3508, image.Rect(0, 0, 2480, 3507)},
		"Letter artwork at 200 ppi":                      {letter, 1750, 2250, image.Rectangle{}},
		"Letter artwork on A4":                           {a4, 2625, 3375, image.Rectangle{}},
		"A4 artwork on Letter":                           {letter, 2552, 3579, image.Rectangle{}},
		"3:4 artwork on Letter":                          {letter, 2550, 3400, image.Rectangle{}},
		"a 6 by 9 inch trade paperback on Letter":        {letter, 1838, 2775, image.Rectangle{}},
		"landscape artwork":                              {letter, 3300, 2550, image.Rectangle{}},
	} {
		got, fits := test.page.region(test.width, test.height)
		if fits != !test.want.Empty() || got != test.want {
			t.Errorf("%s: region %v (fits %v), want %v", name, got, fits, test.want)
		}
	}
}

func TestACoverThatFillsThePageIsPrintedAtThePageProportions(t *testing.T) {
	opener := coverOpener{
		"sha256:bled":  coverImage(t, 2625, 3375),
		"sha256:small": coverImage(t, 1086, 1448),
	}
	limits := DefaultWorkloadLimits()

	cover, body := resolveCover(context.Background(), opener, "sha256:bled", SizeLetter, limits)
	if cover == nil || body == nil {
		t.Fatal("a Letter cover with bleed at 300 ppi was not used")
	}

	if cover.Width != 2550 || cover.Height != 3300 {
		t.Errorf("printed at %dx%d, want the 2550x3300 page", cover.Width, cover.Height)
	}

	for name, test := range map[string]struct {
		id   string
		size Size
	}{
		"too few pixels":  {"sha256:small", SizeLetter},
		"a missing cover": {"sha256:missing", SizeLetter},
		"a card print":    {"sha256:bled", SizeCard46},
	} {
		if cover, _ := resolveCover(context.Background(), opener, test.id, test.size, limits); cover != nil {
			t.Errorf("%s: cover %+v used", name, cover)
		}
	}
}
