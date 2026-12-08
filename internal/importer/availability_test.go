package importer

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"slices"
	"testing"

	"golang.org/x/image/tiff"
)

type availableOCR struct{}

func (availableOCR) ExtractDetailed(context.Context, string, []byte, string) (ocrExtraction, error) {
	return ocrExtraction{}, nil
}

func TestDocumentRuntimeAvailability(t *testing.T) {
	allImageExts := append([]string(nil), documentImageExtensions...)
	allExts := append([]string{".pdf"}, documentImageExtensions...)

	for _, tc := range []struct {
		name       string
		tools      []string
		extensions []string
	}{
		{"none", nil, nil},
		{"no shell", []string{"pdfinfo", "pdftotext", "tesseract"}, nil},
		{"pdf", []string{"/bin/sh", "pdfinfo", "pdftotext"}, []string{".pdf"}},
		{"images", []string{"/bin/sh", "tesseract"}, allImageExts},
		{"paddle images", []string{"/bin/sh", "savorum-ocr"}, allImageExts},
		{"all", []string{"/bin/sh", "pdfinfo", "pdftotext", "pdftoppm", "tesseract"}, allExts},
	} {
		t.Run(tc.name, func(t *testing.T) {
			format, ok := (documentAdapter{}).formatForTools(func(tool string) bool { return slices.Contains(tc.tools, tool) })
			if ok != (len(tc.extensions) > 0) || !slices.Equal(format.Extensions, tc.extensions) {
				t.Fatal(format, ok)
			}
		})
	}

	registry := NewRegistry(plainTextAdapter{}, documentAdapter{OCR: availableOCR{}})
	if len(registry.AvailableFormats()) != 2 || len(registry.Formats()) != 2 {
		t.Fatal("injected provider hidden")
	}

	t.Setenv("PATH", t.TempDir())

	unavailable := NewRegistry(plainTextAdapter{}, documentAdapter{})
	if len(unavailable.AvailableFormats()) != 1 || len(unavailable.Formats()) != 2 {
		t.Fatal("registration or unrelated format changed")
	}
}

func TestOCRLanguageResolutionAndParsing(t *testing.T) {
	t.Parallel()

	langs := parseTesseractLanguages("List of available languages in \"/usr/share/tessdata/\" (4):\neng\nfra\njpn\nosd\nsnum\n")
	if !slices.Equal(langs, []string{"eng", "fra", "jpn"}) {
		t.Fatalf("parseTesseractLanguages = %v", langs)
	}

	for _, tc := range []struct {
		req  string
		want string
	}{
		{"", ""},
		{"en", "eng"},
		{"fr-CA", "fra"},
		{"ja", "jpn"},
		{"fra+eng", "fra+eng"},
		{"fr+en", "fra+eng"},
	} {
		got, err := ResolveOCRLanguage(tc.req, langs)
		if err != nil || got != tc.want {
			t.Fatalf("ResolveOCRLanguage(%q) = %q, %v; want %q", tc.req, got, err, tc.want)
		}
	}

	if _, err := ResolveOCRLanguage("de", langs); err == nil {
		t.Fatal("expected error for uninstalled language")
	}
}

func TestPrepareDocumentImageTranscodesNonNativeFormats(t *testing.T) {
	t.Parallel()

	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})

	var buf bytes.Buffer
	if err := tiff.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}

	probe := (documentAdapter{}).Probe(t.Context(), Input{Name: "scan.tiff", Data: buf.Bytes()})
	if probe.Confidence != ConfidenceContent {
		t.Fatalf("TIFF probe confidence = %v, want ConfidenceContent", probe.Confidence)
	}

	out, outName, err := prepareDocumentImage(buf.Bytes(), "scan.tiff")
	if err != nil {
		t.Fatalf("prepareDocumentImage(TIFF): %v", err)
	}

	if outName != "scaled.png" || !bytes.HasPrefix(out, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("prepared output = %q (prefix %x), want PNG", outName, out[:min(len(out), 8)])
	}
}
