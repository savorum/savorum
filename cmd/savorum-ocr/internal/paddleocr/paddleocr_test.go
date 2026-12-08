package paddleocr

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestResolveModelAndAvailableLanguages(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		req, want, wantDet, wantRec string
	}{
		{"", "eng", v6DetModel, v6RecModel},
		{"en-US", "eng", v6DetModel, v6RecModel},
		{"pt-BR", "por", v6DetModel, v6RecModel},
		{"zh-Hant", "chi_tra", v6DetModel, v6RecModel},
		{"zh", "chi_sim", v6DetModel, v6RecModel},
		{"nb", "nor", v6DetModel, v6RecModel},
		{"ko", "kor", v5DetModel, koreanRecFile},
		{"th", "tha", v5DetModel, thaiRecFile},
		{"el", "ell", v5DetModel, greekRecFile},
		{"ru", "rus", v5DetModel, eslavRecFile},
		{"uk", "ukr", v5DetModel, eslavRecFile},
	} {
		spec, ok := ResolveModel(tc.req)
		if !ok || spec.Code != tc.want || spec.DetModel != tc.wantDet || spec.RecModel != tc.wantRec {
			t.Fatalf("ResolveModel(%q) = (%+v, %v), want (%s, %s, %s)", tc.req, spec, ok, tc.want, tc.wantDet, tc.wantRec)
		}
	}

	for _, unsupported := range []string{"he", "heb", "ar", "ara", "fa", "xx-unknown"} {
		if _, ok := ResolveModel(unsupported); ok {
			t.Fatalf("ResolveModel(%q) unexpectedly succeeded", unsupported)
		}
	}

	dir := t.TempDir()
	for _, name := range []string{v6DetModel, v6RecModel, v5DetModel, thaiRecFile} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("model"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	langs := AvailableLanguages(dir)
	if !slices.Contains(langs, "eng") || !slices.Contains(langs, "jpn") || !slices.Contains(langs, "tha") {
		t.Fatalf("AvailableLanguages = %v, missing expected languages", langs)
	}

	if slices.Contains(langs, "kor") || slices.Contains(langs, "rus") {
		t.Fatalf("AvailableLanguages = %v, included languages without installed models", langs)
	}
}

type fakeDetSession struct {
	pred []float32
	w, h int
}

func (f *fakeDetSession) Run([]float32, []int64) ([]float32, []int64, error) {
	return f.pred, []int64{1, 1, int64(f.h), int64(f.w)}, nil
}

func (*fakeDetSession) RunCTC([]float32, []int64) ([]int32, []float32, int, int, error) {
	return nil, nil, 0, 0, nil
}

func (*fakeDetSession) Metadata(string) string { return "" }
func (*fakeDetSession) Close()                 {}

type fakeRecSession struct {
	dict   string
	tokens [][]int32
	calls  int
}

func (*fakeRecSession) Run([]float32, []int64) ([]float32, []int64, error) { return nil, nil, nil }
func (*fakeRecSession) Close()                                             {}

func (f *fakeRecSession) Metadata(key string) string {
	if key == "character" {
		return f.dict
	}

	return ""
}

func (f *fakeRecSession) RunCTC(_ []float32, shape []int64) ([]int32, []float32, int, int, error) {
	batch, steps := int(shape[0]), 8
	ids := make([]int32, batch*steps)
	probs := make([]float32, batch*steps)

	for bi := range batch {
		seq := f.tokens[f.calls%len(f.tokens)]
		f.calls++

		for step, tok := range seq {
			if step < steps {
				ids[bi*steps+step] = tok
				probs[bi*steps+step] = 0.95
			}
		}
	}

	return ids, probs, batch, steps, nil
}

func TestRecognizeImagePipelineWithMockSessions(t *testing.T) {
	t.Parallel()

	img := image.NewRGBA(image.Rect(0, 0, 320, 160))

	for y := range 160 {
		for x := range 320 {
			img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}

	path := filepath.Join(t.TempDir(), "page.png")

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	pred := make([]float32, 320*160)

	for y := 40; y < 70; y++ {
		for x := 30; x < 180; x++ {
			pred[y*320+x] = 0.9
		}
	}

	opener := func(modelPath string) (Session, error) {
		if filepath.Base(modelPath) == v6DetModel {
			return &fakeDetSession{pred: pred, w: 320, h: 160}, nil
		}

		return &fakeRecSession{dict: "A\nB\nC", tokens: [][]int32{{1, 1, 0, 2, 3}}}, nil
	}

	boxes, err := RecognizeImage(path, Options{
		ModelDir:      "/unused",
		Language:      "en",
		SessionOpener: opener,
	})
	if err != nil {
		t.Fatalf("RecognizeImage: %v", err)
	}

	if len(boxes) != 1 || boxes[0].Text != "ABC" {
		t.Fatalf("boxes = %+v, want 1 box with text ABC", boxes)
	}
}

func TestRecognizeImagesBatchesModelsAndRetriesRotation(t *testing.T) {
	t.Parallel()

	img := image.NewRGBA(image.Rect(0, 0, 160, 160))
	path1 := filepath.Join(t.TempDir(), "p1.png")
	path2 := filepath.Join(t.TempDir(), "p2.png")

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{path1, path2} {
		if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	pred := make([]float32, 160*160)

	for y := 40; y < 70; y++ {
		for x := 20; x < 140; x++ {
			pred[y*160+x] = 0.9
		}
	}

	var detOpens, recOpens int

	opener := func(modelPath string) (Session, error) {
		if filepath.Base(modelPath) == v6DetModel {
			detOpens++
			return &fakeDetSession{pred: pred, w: 160, h: 160}, nil
		}

		recOpens++

		return &fakeRecSession{dict: "A\nB\nC\nD\nE\nF\nG\nH", tokens: [][]int32{{1, 2, 3, 4, 5, 6, 7, 8}}}, nil
	}

	pages, err := RecognizeImages([]string{path1, path2}, Options{ModelDir: "/unused", Language: "en", SessionOpener: opener})
	if err != nil {
		t.Fatalf("RecognizeImages: %v", err)
	}

	if detOpens != 1 || recOpens != 1 || len(pages) != 2 || pages[0][0].Text != "ABCDEFGH" || pages[1][0].Text != "ABCDEFGH" {
		t.Fatalf("batch opens=(%d,%d) pages=%+v", detOpens, recOpens, pages)
	}
}

func TestRecognizeImageRetriesWhenUprightProducesNoText(t *testing.T) {
	t.Parallel()

	img := image.NewRGBA(image.Rect(0, 0, 120, 160))
	path := filepath.Join(t.TempDir(), "sideways.png")

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	var detCall int

	opener := func(modelPath string) (Session, error) {
		if filepath.Base(modelPath) == v6DetModel {
			detCall++
			pred := make([]float32, 160*120)

			if detCall == 2 {
				for y := 40; y < 70; y++ {
					for x := 20; x < 140; x++ {
						pred[y*160+x] = 0.9
					}
				}
			}

			w, h := 120, 160
			if detCall == 2 || detCall == 3 {
				w, h = 160, 120
			}

			return &fakeDetSession{pred: pred, w: w, h: h}, nil
		}

		return &fakeRecSession{dict: "A\nB\nC\nD\nE\nF\nG\nH\nI\nJ\nK\nL", tokens: [][]int32{{1, 2, 3, 4, 5, 6, 7, 8}}}, nil
	}

	boxes, err := RecognizeImage(path, Options{ModelDir: "/unused", Language: "en", SessionOpener: opener})
	if err != nil {
		t.Fatalf("RecognizeImage: %v", err)
	}

	if len(boxes) != 1 || boxes[0].Text != "ABCDEFGH" {
		t.Fatalf("rotated boxes = %+v, want ABCDEFGH", boxes)
	}
}

func TestLoadImageKeepsStraightColorAcrossPNGBitDepths(t *testing.T) {
	narrow := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	wide := image.NewNRGBA64(narrow.Bounds())
	narrow.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 128})
	wide.SetNRGBA64(0, 0, color.NRGBA64{R: 65535, A: 0x8080})

	for _, src := range []image.Image{narrow, wide} {
		var data bytes.Buffer
		if err := png.Encode(&data, src); err != nil {
			t.Fatal(err)
		}

		path := filepath.Join(t.TempDir(), "scan.png")
		if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := LoadImage(path, 10)
		if err != nil || !slices.Equal(got.Pix, []byte{0, 0, 255}) {
			t.Fatalf("BGR=%v err=%v", got, err)
		}
	}
}
