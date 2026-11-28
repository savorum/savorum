package importer

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/savorum/savorum/internal/imaging"
)

var (
	documentImageExtensions = []string{".png", ".jpg", ".jpeg", ".webp", ".heic", ".heif", ".avif", ".tif", ".tiff", ".jxl"}
	documentImageMediaTypes = []string{"image/png", "image/jpeg", "image/webp", "image/heic", "image/heif", "image/avif", "image/tiff", "image/jxl"}
)

var bcp47ToOCRCode = map[string]string{
	"ar": "ara", "bg": "bul", "ca": "cat", "cs": "ces", "da": "dan", "de": "deu",
	"el": "ell", "en": "eng", "es": "spa", "et": "est", "fa": "fas", "fi": "fin",
	"fr": "fra", "he": "heb", "hi": "hin", "hr": "hrv", "hu": "hun", "id": "ind",
	"it": "ita", "ja": "jpn", "ko": "kor", "lt": "lit", "lv": "lav", "nb": "nor",
	"nl": "nld", "nn": "nor", "no": "nor", "pl": "pol", "pt": "por", "ro": "ron",
	"ru": "rus", "sk": "slk", "sl": "slv", "sr": "srp", "sv": "swe", "th": "tha",
	"tr": "tur", "uk": "ukr", "ur": "urd", "vi": "vie",
	"zh": "chi_sim", "zh-cn": "chi_sim", "zh-hans": "chi_sim", "zh-sg": "chi_sim",
	"zh-hant": "chi_tra", "zh-hk": "chi_tra", "zh-mo": "chi_tra", "zh-tw": "chi_tra",
}

const (
	documentMaxBytes       = 32 << 20
	maxDocumentPages       = 8
	maxDocumentTextBytes   = 8 << 20
	maxDocumentReportBytes = 64 << 20
	maxDocumentImagePixels = 12_600_000
	maxDarkCheckPixels     = 4_500_000
	paddleMaxSide          = 2000
)

var documentImageLimits = imaging.Limits{Width: 32768, Height: 32768, Pixels: 40_000_000}

type ocrExtraction struct {
	text          string
	lowConfidence bool
}

// ocrAdapter isolates one local OCR engine behind a uniform probe, image
// preparation, language resolution, and geometry extraction contract.
type ocrAdapter interface {
	probe() (installed bool, langs []string)
	timeout() time.Duration
	pdfScaleTo() string
	prepareImage(data []byte, name string) ([]byte, string, error)
	resolveLanguage(parts, installed []string) (string, bool)
	recognizeImage(ctx context.Context, path, lang string) (ocrExtraction, error)
	recognizePDFPages(ctx context.Context, paths []string, lang string) ([]ocrExtraction, error)
}

var defaultOCRAdapters = []ocrAdapter{
	paddleOCRAdapter{},
	tesseractOCRAdapter{},
}

type probedOCRAdapter struct {
	adapter   ocrAdapter
	installed bool
	langs     []string
}

type ocrEnvironment struct {
	adapters []probedOCRAdapter
	allLangs []string
}

type ocrPlan struct {
	adapter ocrAdapter
	lang    string
}

var (
	ocrEnvMu    sync.Mutex
	ocrEnvKey   string
	ocrEnvCache ocrEnvironment
)

func discoverOCREnvironment() ocrEnvironment {
	key := os.Getenv("PATH") + "\x00" + os.Getenv("SAVORUM_OCR_MODELS") + "\x00" + os.Getenv("TESSDATA_PREFIX")

	ocrEnvMu.Lock()
	if ocrEnvKey == key {
		cached := ocrEnvCache
		ocrEnvMu.Unlock()

		return cached
	}
	ocrEnvMu.Unlock()

	env := probeOCREnvironment(defaultOCRAdapters)

	ocrEnvMu.Lock()
	ocrEnvKey = key
	ocrEnvCache = env
	ocrEnvMu.Unlock()

	return env
}

func probeOCREnvironment(adapters []ocrAdapter) ocrEnvironment {
	var (
		env      ocrEnvironment
		combined []string
	)

	for _, adapter := range adapters {
		installed, langs := adapter.probe()
		env.adapters = append(env.adapters, probedOCRAdapter{adapter: adapter, installed: installed, langs: langs})
		combined = append(combined, langs...)
	}

	sort.Strings(combined)
	env.allLangs = slices.Compact(combined)

	return env
}

func selectOCRAdapter(requested string, env ocrEnvironment) (ocrPlan, error) {
	trimmed := strings.TrimSpace(requested)
	if trimmed == "" {
		for _, p := range env.adapters {
			if !p.installed {
				continue
			}

			if lang, ok := p.adapter.resolveLanguage(nil, p.langs); ok {
				return ocrPlan{adapter: p.adapter, lang: lang}, nil
			}
		}

		return ocrPlan{}, requireDocumentTools("tesseract")
	}

	resolved, err := ResolveOCRLanguage(trimmed, env.allLangs)
	if err != nil {
		return ocrPlan{}, err
	}

	parts := strings.Split(resolved, "+")

	for _, p := range env.adapters {
		if !p.installed {
			continue
		}

		if lang, ok := p.adapter.resolveLanguage(parts, p.langs); ok {
			return ocrPlan{adapter: p.adapter, lang: lang}, nil
		}
	}

	return ocrPlan{}, fmt.Errorf("OCR language %q is not installed on this Savorum host (available: %s)", requested, strings.Join(env.allLangs, ", "))
}

type paddleOCRAdapter struct{}

func (paddleOCRAdapter) probe() (bool, []string) {
	if _, err := exec.LookPath("savorum-ocr"); err != nil {
		return false, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	out := cappedBuffer{max: 64 << 10}
	if err := runOCRTool(ctx, &out, "savorum-ocr", "-list-langs"); err != nil {
		return true, nil
	}

	return true, parseOCRLanguageLines(out.b.String(), false)
}

func (paddleOCRAdapter) timeout() time.Duration { return 45 * time.Second }
func (paddleOCRAdapter) pdfScaleTo() string     { return strconv.Itoa(paddleMaxSide) }

func (paddleOCRAdapter) prepareImage(data []byte, name string) ([]byte, string, error) {
	return prepareDocumentImageScaled(data, name, 0, paddleMaxSide, false)
}

func (paddleOCRAdapter) resolveLanguage(parts, installed []string) (string, bool) {
	if len(parts) == 0 {
		return "eng", slices.Contains(installed, "eng")
	}

	if !allInSet(parts, installed) {
		return "", false
	}

	for _, part := range parts {
		switch part {
		case "kor", "rus", "ukr", "ell", "tha":
			return part, true
		}
	}

	return parts[0], true
}

func (paddleOCRAdapter) recognizeImage(ctx context.Context, path, lang string) (ocrExtraction, error) {
	out := cappedBuffer{max: maxDocumentReportBytes}
	if err := runOCRTool(ctx, &out, "savorum-ocr", "-lang", lang, path); err != nil {
		return ocrExtraction{}, err
	}

	if err := ctx.Err(); err != nil {
		return ocrExtraction{}, err
	}

	words, err := paddleLayoutWords(out.b.Bytes())
	if err != nil {
		return ocrExtraction{}, err
	}

	text := documentPageTextForLanguage(words, lang)

	return ocrExtraction{text: text, lowConfidence: isLowOCRConfidence(words, text)}, nil
}

func (a paddleOCRAdapter) recognizePDFPages(ctx context.Context, paths []string, lang string) ([]ocrExtraction, error) {
	if len(paths) == 1 {
		ext, err := a.recognizeImage(ctx, paths[0], lang)
		if err != nil {
			return nil, err
		}

		return []ocrExtraction{ext}, nil
	}

	args := make([]string, 0, len(paths)+2)
	args = append(args, "-lang", lang)
	args = append(args, paths...)

	out := cappedBuffer{max: maxDocumentReportBytes}
	if err := runOCRTool(ctx, &out, "savorum-ocr", args...); err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	pages, err := paddleLayoutPages(out.b.Bytes())
	if err != nil {
		return nil, err
	}

	if len(pages) != len(paths) {
		return nil, fmt.Errorf("OCR page count %d does not match %d", len(pages), len(paths))
	}

	results := make([]ocrExtraction, len(pages))
	for i, words := range pages {
		text := documentPageTextForLanguage(words, lang)
		results[i] = ocrExtraction{text: text, lowConfidence: isLowOCRConfidence(words, text)}
	}

	return results, nil
}

type tesseractOCRAdapter struct{}

func (tesseractOCRAdapter) probe() (bool, []string) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		return false, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	out := cappedBuffer{max: 64 << 10}
	if err := runDocumentTool(ctx, &out, "tesseract", "--list-langs"); err != nil {
		return true, nil
	}

	return true, parseOCRLanguageLines(out.b.String(), true)
}

func (tesseractOCRAdapter) timeout() time.Duration { return 20 * time.Second }
func (tesseractOCRAdapter) pdfScaleTo() string     { return "2048" }

func (tesseractOCRAdapter) prepareImage(data []byte, name string) ([]byte, string, error) {
	return prepareDocumentImageScaled(data, name, maxDocumentImagePixels, 0, true)
}

func (tesseractOCRAdapter) resolveLanguage(parts, installed []string) (string, bool) {
	if len(parts) == 0 {
		return "", true
	}

	if !allInSet(parts, installed) {
		return "", false
	}

	return strings.Join(parts, "+"), true
}

func (a tesseractOCRAdapter) recognizeImage(ctx context.Context, path, lang string) (ocrExtraction, error) {
	return a.recognize(ctx, path, lang, "200")
}

func (a tesseractOCRAdapter) recognizePDFPages(ctx context.Context, paths []string, lang string) ([]ocrExtraction, error) {
	results := make([]ocrExtraction, len(paths))
	for i, path := range paths {
		ext, err := a.recognize(ctx, path, lang, "150")
		if err != nil {
			return nil, err
		}

		results[i] = ext
	}

	return results, nil
}

func (tesseractOCRAdapter) recognize(ctx context.Context, path, lang, dpi string) (ocrExtraction, error) {
	args := []string{path, "stdout", "--dpi", dpi}
	if lang != "" {
		args = append(args, "-l", lang)
	}

	args = append(args, "tsv")

	out := cappedBuffer{max: maxDocumentReportBytes}
	if err := runDocumentTool(ctx, &out, "tesseract", args...); err != nil {
		return ocrExtraction{}, err
	}

	if err := ctx.Err(); err != nil {
		return ocrExtraction{}, err
	}

	var words []layoutWord
	if isRTLOCRLanguage(lang) {
		words = tesseractLayoutLines(out.b.Bytes())
	} else {
		words = tesseractLayoutWords(out.b.Bytes())
	}

	text := documentPageTextForLanguage(words, lang)

	return ocrExtraction{text: text, lowConfidence: isLowOCRConfidence(words, text)}, nil
}

func parseOCRLanguageLines(output string, skipTesseractMeta bool) []string {
	var langs []string

	for line := range strings.SplitSeq(output, "\n") {
		code := strings.TrimSpace(line)
		if code == "" {
			continue
		}

		if skipTesseractMeta && (strings.HasPrefix(code, "List of available languages") || code == "osd" || code == "snum") {
			continue
		}

		langs = append(langs, code)
	}

	sort.Strings(langs)

	return slices.Compact(langs)
}

func parseTesseractLanguages(output string) []string {
	return parseOCRLanguageLines(output, true)
}

// AvailableOCRLanguages returns the sorted union of language codes available
// across installed local OCR adapters.
func AvailableOCRLanguages() []string {
	discovered := discoverOCREnvironment().allLangs
	if len(discovered) == 0 {
		return nil
	}

	return append([]string(nil), discovered...)
}

// ResolveOCRLanguage maps a BCP 47 tag or canonical OCR code (or "+"-joined
// list) to installed language codes.
func ResolveOCRLanguage(requested string, installed []string) (string, error) {
	trimmed := strings.TrimSpace(requested)
	if trimmed == "" {
		return "", nil
	}

	if len(trimmed) > 64 {
		return "", fmt.Errorf("OCR language %q is invalid", requested)
	}

	parts := strings.Split(trimmed, "+")
	if len(parts) > 4 {
		return "", fmt.Errorf("OCR language %q names too many languages", requested)
	}

	resolved := make([]string, 0, len(parts))
	for _, raw := range parts {
		part := strings.ToLower(strings.TrimSpace(raw))
		if part == "" {
			return "", fmt.Errorf("OCR language %q is invalid", requested)
		}

		code := part
		if !slices.Contains(installed, code) {
			if mapped, ok := bcp47ToOCRCode[part]; ok && slices.Contains(installed, mapped) {
				code = mapped
			} else if base, _, ok := strings.Cut(part, "-"); ok {
				if mapped, ok := bcp47ToOCRCode[base]; ok && slices.Contains(installed, mapped) {
					code = mapped
				}
			}
		}

		if !slices.Contains(installed, code) {
			if len(installed) == 0 {
				return "", fmt.Errorf("OCR language %q is not installed on this Savorum host", raw)
			}

			return "", fmt.Errorf("OCR language %q is not installed on this Savorum host (available: %s)", raw, strings.Join(installed, ", "))
		}

		if !slices.Contains(resolved, code) {
			resolved = append(resolved, code)
		}
	}

	return strings.Join(resolved, "+"), nil
}

func allInSet(items, set []string) bool {
	for _, item := range items {
		if !slices.Contains(set, item) {
			return false
		}
	}

	return true
}

func isRTLOCRLanguage(lang string) bool {
	for part := range strings.SplitSeq(lang, "+") {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "ar", "ara", "he", "heb", "fa", "fas", "ur", "urd":
			return true
		}
	}

	return false
}

func isCJKOCRLanguage(lang string) bool {
	for part := range strings.SplitSeq(lang, "+") {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "ja", "jpn", "zh", "zh-hans", "zh-hant", "zh-cn", "zh-tw", "zh-hk", "chi_sim", "chi_tra":
			return true
		}
	}

	return false
}

type documentTool struct {
	command string
	product string
	install string
	purpose string
}

var documentTools = []documentTool{
	{command: "pdfinfo", product: "Poppler", install: "brew install poppler, or apt install poppler-utils", purpose: "check the page count of a PDF"},
	{command: "pdftotext", product: "Poppler", install: "brew install poppler, or apt install poppler-utils", purpose: "read the text in a PDF"},
	{command: "pdftoppm", product: "Poppler", install: "brew install poppler, or apt install poppler-utils", purpose: "turn the pages of a scanned PDF into images"},
	{command: "tesseract", product: "Tesseract OCR", install: "brew install tesseract, or apt install tesseract-ocr", purpose: "recognise the text in an image"},
}

func requireDocumentTools(commands ...string) error {
	for _, command := range commands {
		if _, err := exec.LookPath(command); err == nil {
			continue
		}

		for _, tool := range documentTools {
			if tool.command == command {
				return fmt.Errorf(
					"local extraction needs the %s command from %s to %s, and it is not installed on this Savorum host: install it with %s, then import the file again",
					tool.command, tool.product, tool.purpose, tool.install,
				)
			}
		}

		return fmt.Errorf("local extraction needs the %s command, and it is not installed on this Savorum host", command)
	}

	return nil
}

// OCRProvider extracts text from a local document path.
type OCRProvider interface {
	Extract(context.Context, string, []byte) (string, error)
}

// LanguageOCRProvider is optionally implemented by OCR providers that accept a
// language hint.
type LanguageOCRProvider interface {
	ExtractWithLanguage(context.Context, string, []byte, string) (string, error)
}

type cappedBuffer struct {
	b   bytes.Buffer
	max int
}

func (w *cappedBuffer) Write(p []byte) (int, error) {
	if len(p) > w.max-w.b.Len() {
		return 0, errDocumentOutputLimit
	}

	written, err := w.b.Write(p)
	if err != nil {
		return written, fmt.Errorf("buffer extracted text: %w", err)
	}

	return written, nil
}

type detailedOCRProvider interface {
	ExtractDetailed(context.Context, string, []byte, string) (ocrExtraction, error)
}

type localOCR struct{}

func (l localOCR) Extract(ctx context.Context, name string, data []byte) (string, error) {
	return l.ExtractWithLanguage(ctx, name, data, "")
}

func (l localOCR) ExtractWithLanguage(ctx context.Context, name string, data []byte, ocrLanguage string) (string, error) {
	ext, err := l.ExtractDetailed(ctx, name, data, ocrLanguage)

	return ext.text, err
}

func (localOCR) ExtractDetailed(ctx context.Context, name string, data []byte, ocrLanguage string) (ocrExtraction, error) {
	if err := ctx.Err(); err != nil {
		return ocrExtraction{}, err
	}

	if len(data) > documentMaxBytes {
		return ocrExtraction{}, fmt.Errorf("document exceeds limit")
	}

	release, err := acquireDocumentWork(ctx)
	if err != nil {
		return ocrExtraction{}, err
	}
	defer release()

	dir, err := os.MkdirTemp("", "savorum-extract-")
	if err != nil {
		return ocrExtraction{}, fmt.Errorf("create document extraction workspace: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	if strings.HasSuffix(strings.ToLower(name), ".pdf") || bytes.HasPrefix(data, []byte("%PDF-")) {
		return extractLocalPDF(ctx, dir, name, data, ocrLanguage)
	}

	return extractLocalImage(ctx, dir, name, data, ocrLanguage)
}

func extractLocalImage(ctx context.Context, dir, name string, data []byte, ocrLanguage string) (ocrExtraction, error) {
	if err := validateDocumentImage(data); err != nil {
		return ocrExtraction{}, err
	}

	plan, err := selectOCRAdapter(ocrLanguage, discoverOCREnvironment())
	if err != nil {
		return ocrExtraction{}, err
	}

	prepared, outName, err := plan.adapter.prepareImage(data, name)
	if err != nil {
		return ocrExtraction{}, err
	}

	in := filepath.Join(dir, "input"+filepath.Ext(outName))
	if err := os.WriteFile(in, prepared, 0o600); err != nil {
		return ocrExtraction{}, fmt.Errorf("stage document for extraction: %w", err)
	}

	cctx, cancel := context.WithTimeout(ctx, plan.adapter.timeout())
	defer cancel()

	return plan.adapter.recognizeImage(cctx, in, plan.lang)
}

func extractLocalPDF(ctx context.Context, dir, name string, data []byte, ocrLanguage string) (ocrExtraction, error) {
	in := filepath.Join(dir, "input"+filepath.Ext(name))
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return ocrExtraction{}, fmt.Errorf("stage document for extraction: %w", err)
	}

	if err := requireDocumentTools("pdftotext"); err != nil {
		return ocrExtraction{}, err
	}

	textCtx, cancelText := context.WithTimeout(ctx, 20*time.Second)
	defer cancelText()

	pages, err := extractPDFPageText(textCtx, in)
	if err != nil {
		return ocrExtraction{}, err
	}

	if len(pages) > maxDocumentPages {
		return ocrExtraction{}, fmt.Errorf("PDF exceeds eight page limit")
	}

	lowConfidence := false

	if blanks := countBlankPages(pages); blanks > 0 {
		plan, err := selectOCRAdapter(ocrLanguage, discoverOCREnvironment())
		if err != nil {
			return ocrExtraction{}, err
		}

		ocrCtx, cancelOCR := context.WithTimeout(ctx, max(20*time.Second, time.Duration(blanks)*plan.adapter.timeout()))
		defer cancelOCR()

		pages, lowConfidence, err = replaceBlankPDFPages(ocrCtx, dir, in, pages, plan)
		if err != nil {
			return ocrExtraction{}, err
		}

		if err := ocrCtx.Err(); err != nil {
			return ocrExtraction{}, err
		}
	}

	joined, err := joinDocumentPages(pages)
	if err != nil {
		return ocrExtraction{}, err
	}

	return ocrExtraction{text: joined, lowConfidence: lowConfidence}, nil
}

func validateDocumentImage(data []byte) error {
	if _, _, err := imaging.Measure(data, documentImageLimits); err != nil {
		return fmt.Errorf("unsupported or invalid image: %w", err)
	}

	return nil
}

func prepareDocumentImage(data []byte, name string) ([]byte, string, error) {
	return prepareDocumentImageScaled(data, name, maxDocumentImagePixels, 0, true)
}

// prepareDocumentImageScaled returns upright PNG/JPEG inputs unchanged when
// within maxPixels (except dark-mode screenshots sent to grayscale/Tesseract,
// which are inverted to dark-on-light); rotated, oversized, and other formats
// are oriented and transcoded via internal/imaging before launching OCR.
func prepareDocumentImageScaled(data []byte, name string, maxPixels, maxSide int, grayscale bool) ([]byte, string, error) {
	config, format, err := imaging.Measure(data, documentImageLimits)
	if err != nil {
		return nil, "", fmt.Errorf("unsupported or invalid image: %w", err)
	}

	pixels := config.Width * config.Height
	uprightNative := (format == imaging.PNG || format == imaging.JPEG) && imaging.Orientation(data, format) == 1
	withinPixels := maxPixels == 0 || pixels <= maxPixels

	if uprightNative && withinPixels && (!grayscale || pixels > maxDarkCheckPixels) {
		return data, name, nil
	}

	decoded, err := imaging.Decode(data, documentImageLimits)
	if err != nil {
		return nil, "", fmt.Errorf("unsupported or invalid image: %w", err)
	}

	width, height := decoded.Size()
	outWidth, outHeight := fitImageBounds(width, height, maxPixels, maxSide)
	target := imaging.Reduce(decoded, image.Rect(0, 0, width, height), outWidth, outHeight)

	if grayscale {
		gray := image.NewGray(target.Bounds())
		draw.Draw(gray, gray.Bounds(), target, target.Bounds().Min, draw.Src)

		dark := isDarkModeScreenshot(gray)
		if uprightNative && withinPixels && !dark {
			debug.FreeOSMemory()
			return data, name, nil
		}

		if dark {
			invertGray(gray)
		}

		target = gray
	}

	var out bytes.Buffer

	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&out, target); err != nil {
		return nil, "", fmt.Errorf("prepare image for text recognition: %w", err)
	}

	// Return decoded pixels to the OS before spawning the OCR child process.
	debug.FreeOSMemory()

	return out.Bytes(), "scaled.png", nil
}

// isDarkModeScreenshot reports whether gray has a dark background alongside
// bright text strokes, avoiding false positives on blank dark frames.
func isDarkModeScreenshot(gray *image.Gray) bool {
	b := gray.Bounds()

	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return false
	}

	stepX, stepY := max(1, w/64), max(1, h/64)

	var total, dark, bright int

	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			v := gray.GrayAt(x, y).Y
			total++

			if v < 96 {
				dark++
			} else if v >= 160 {
				bright++
			}
		}
	}

	return total > 0 && float64(dark) >= 0.6*float64(total) && float64(bright) >= 0.005*float64(total)
}

func invertGray(gray *image.Gray) {
	for i, v := range gray.Pix {
		gray.Pix[i] = 255 - v
	}
}

func fitImageBounds(width, height, maxPixels, maxSide int) (int, int) {
	outW, outH := width, height
	if maxPixels > 0 && outW*outH > maxPixels {
		scale := math.Sqrt(float64(maxPixels) / float64(outW*outH))
		outW = max(1, int(float64(outW)*scale))
		outH = max(1, int(float64(outH)*scale))
	}

	if maxSide > 0 && max(outW, outH) > maxSide {
		scale := float64(maxSide) / float64(max(outW, outH))
		outW = max(1, int(math.Round(float64(outW)*scale)))
		outH = max(1, int(math.Round(float64(outH)*scale)))
	}

	return outW, outH
}

func joinDocumentPages(pages []string) (string, error) {
	out := cappedBuffer{max: maxDocumentTextBytes}

	for index, page := range pages {
		if index > 0 {
			if _, err := out.Write([]byte("\n")); err != nil {
				return "", err
			}
		}

		if _, err := out.Write([]byte(page)); err != nil {
			return "", err
		}
	}

	return out.b.String(), nil
}

func extractPDFPageText(ctx context.Context, inputPath string) ([]string, error) {
	count, err := countPDFPages(ctx, inputPath)
	if err != nil {
		return nil, err
	}

	out := cappedBuffer{max: maxDocumentReportBytes}
	if err := runDocumentTool(ctx, &out, "pdftotext", "-f", "1", "-l", strconv.Itoa(count), "-bbox-layout", inputPath, "-"); err != nil {
		return nil, err
	}

	pages, err := pdfLayoutPages(out.b.Bytes())
	if err != nil {
		return nil, err
	}

	if len(pages) != count {
		return nil, fmt.Errorf("PDF page geometry does not match page count")
	}

	texts := make([]string, 0, len(pages))
	for _, words := range pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		texts = append(texts, documentPageText(words))
	}

	return texts, nil
}

func countPDFPages(ctx context.Context, inputPath string) (int, error) {
	if err := requireDocumentTools("pdfinfo"); err != nil {
		return 0, err
	}

	out := cappedBuffer{max: 64 << 10}
	if err := runDocumentTool(ctx, &out, "pdfinfo", inputPath); err != nil {
		return 0, err
	}

	count := 0

	for line := range strings.SplitSeq(out.b.String(), "\n") {
		if !strings.HasPrefix(line, "Pages:") {
			continue
		}

		if count != 0 {
			return 0, fmt.Errorf("invalid PDF page count")
		}

		value, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Pages:")))
		if err != nil || value < 1 {
			return 0, fmt.Errorf("invalid PDF page count")
		}

		if value > maxDocumentPages {
			return 0, fmt.Errorf("PDF exceeds eight page limit")
		}

		count = value
	}

	if count == 0 {
		return 0, fmt.Errorf("missing PDF page count")
	}

	return count, nil
}

func countBlankPages(pages []string) int {
	count := 0

	for _, page := range pages {
		if strings.TrimSpace(page) == "" {
			count++
		}
	}

	return count
}

func replaceBlankPDFPages(ctx context.Context, dir, inputPath string, textPages []string, plan ocrPlan) ([]string, bool, error) {
	if err := requireDocumentTools("pdftoppm"); err != nil {
		return nil, false, err
	}

	var (
		blankIndices []int
		blankPaths   []string
	)

	for index, text := range textPages {
		if strings.TrimSpace(text) != "" {
			continue
		}

		page := strconv.Itoa(index + 1)

		out := cappedBuffer{max: 8 << 20}
		if err := runDocumentTool(ctx, &out, "pdftoppm", "-f", page, "-l", page, "-singlefile", "-png", "-scale-to", plan.adapter.pdfScaleTo(), inputPath); err != nil {
			return nil, false, fmt.Errorf("render scanned PDF page %s: %w", page, err)
		}

		if err := validateDocumentImage(out.b.Bytes()); err != nil {
			return nil, false, fmt.Errorf("rendered PDF page %s: %w", page, err)
		}

		imagePath := filepath.Join(dir, "page-"+page+".png")
		if err := os.WriteFile(imagePath, out.b.Bytes(), 0o600); err != nil {
			return nil, false, fmt.Errorf("stage rendered PDF page %s: %w", page, err)
		}

		blankIndices = append(blankIndices, index)
		blankPaths = append(blankPaths, imagePath)
	}

	if len(blankPaths) == 0 {
		return textPages, false, nil
	}

	recognized, err := plan.adapter.recognizePDFPages(ctx, blankPaths, plan.lang)
	if err != nil {
		return nil, false, fmt.Errorf("scanned PDF pages: %w", err)
	}

	result := append([]string(nil), textPages...)
	lowConfidence := false

	for i, index := range blankIndices {
		result[index] = recognized[i].text
		if recognized[i].lowConfidence {
			lowConfidence = true
		}
	}

	return result, lowConfidence, nil
}

type documentAdapter struct{ OCR OCRProvider }

func (documentAdapter) Format() Format {
	return Format{
		InputKinds:   []string{"file"},
		MediaTypes:   append([]string{"application/pdf"}, documentImageMediaTypes...),
		ID:           "document",
		Name:         "PDF or image",
		Version:      "1",
		Extensions:   append([]string{".pdf"}, documentImageExtensions...),
		Capabilities: Capabilities{Images: true, SourceIdentity: true},
	}
}

func (documentAdapter) Probe(_ context.Context, in Input) ProbeResult {
	if bytes.HasPrefix(in.Data, []byte("%PDF-")) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "PDF signature"}
	}

	if len(in.Data) > 0 && imaging.Decodable(imaging.Detect(in.Data)) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "image signature"}
	}

	n := strings.ToLower(in.Name)
	for _, ext := range documentImageExtensions {
		if strings.HasSuffix(n, ext) {
			return ProbeResult{Confidence: ConfidenceExtension, Reason: "image extension"}
		}
	}

	return ProbeResult{}
}

func (a documentAdapter) Import(ctx context.Context, in Input, options Options) (ImportBatch, error) {
	p := a.OCR
	if p == nil {
		p = localOCR{}
	}

	var (
		ext ocrExtraction
		err error
	)
	if dp, ok := p.(detailedOCRProvider); ok {
		ext, err = dp.ExtractDetailed(ctx, in.Name, in.Data, options.OCRLanguage)
	} else if lp, ok := p.(LanguageOCRProvider); ok && strings.TrimSpace(options.OCRLanguage) != "" {
		ext.text, err = lp.ExtractWithLanguage(ctx, in.Name, in.Data, options.OCRLanguage)
	} else {
		ext.text, err = p.Extract(ctx, in.Name, in.Data)
	}

	if err != nil {
		return ImportBatch{}, err
	}

	text := normalizeOCRText(ext.text)

	b, err := plainTextAdapter{}.Import(ctx, Input{Name: in.Name, Data: []byte(text)}, Options{OCRLanguage: options.OCRLanguage})
	if err != nil {
		return b, err
	}

	b.Source.Format = a.Format()
	b.Source.InputName = in.Name

	for i := range b.Recipes {
		b.Recipes[i].Diagnostics = append(b.Recipes[i].Diagnostics, Diagnostic{
			Code:     "extracted_text",
			Class:    DiagnosticInformational,
			Severity: SeverityInfo,
			Message:  "Recipe text was extracted locally; review OCR and parsing results.",
		})
		if ext.lowConfidence {
			b.Recipes[i].Diagnostics = append(b.Recipes[i].Diagnostics, Diagnostic{
				Code:     "ocr_low_confidence",
				Class:    DiagnosticActionable,
				Severity: SeverityWarning,
				Area:     "source",
				Message:  "OCR confidence was low; try selecting the recipe's language and re-scanning.",
			})
		}
	}

	return b, nil
}

var ocrFractionReplacer = strings.NewReplacer(
	"½/2", "½",
	"¼/4", "¼",
	"¾/4", "¾",
	"⅓/3", "⅓",
	"⅔/3", "⅔",
)

func normalizeOCRText(text string) string {
	return ocrFractionReplacer.Replace(text)
}

func ocrLanguageToLocale(raw string) string {
	first, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(raw)), "+")
	if first == "" {
		return ""
	}

	for tag, code := range bcp47ToOCRCode {
		if code == first && !strings.Contains(tag, "-") {
			return tag
		}
	}

	switch first {
	case "chi_sim":
		return "zh-Hans"
	case "chi_tra":
		return "zh-Hant"
	default:
		return first
	}
}
