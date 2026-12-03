package paddleocr

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
)

const (
	defaultDetLimit     = 960
	defaultMaxSide      = 2000
	defaultScoreFloor   = 0.5
	retryMeanScoreFloor = 0.72
	earlyStopMeanScore  = 0.85
)

// Options configures a PaddleOCR recognition run.
type Options struct {
	ModelDir      string
	Language      string
	DetLimit      int
	MaxImageSide  int
	BatchSize     int
	SessionOpener SessionOpener
}

// TextBox is one recognized text box in image coordinates [x0, y0, x1, y1].
type TextBox struct {
	Text  string     `json:"text"`
	Box   [4]float64 `json:"box"`
	Score float64    `json:"score,omitempty"`
}

// RecognizeImage loads an image, detects text boxes, and recognizes each box.
// When the upright pass produces low confidence or sideways boxes on a
// non-CJK page (e.g. EXIF-stripped rotated photos), it retries 90/270/180
// degree rotations and returns the highest-scoring orientation.
func RecognizeImage(path string, opts Options) ([]TextBox, error) {
	pages, err := RecognizeImages([]string{path}, opts)
	if err != nil {
		return nil, err
	}

	return pages[0], nil
}

// RecognizeImages processes one or more images while loading each ONNX model
// once across the batch. Detection finishes and frees page pixels before the
// recognizer opens so peak RSS stays bounded.
func RecognizeImages(paths []string, opts Options) ([][]TextBox, error) {
	if len(paths) == 0 {
		return nil, nil
	}

	spec, ok := ResolveModel(opts.Language)
	if !ok {
		return nil, fmt.Errorf("unsupported PaddleOCR language %q", opts.Language)
	}

	opener := opts.SessionOpener
	if opener == nil {
		opener = OpenORTSession
	}

	detLimit := opts.DetLimit
	if detLimit <= 0 {
		detLimit = defaultDetLimit
	}

	maxSide := opts.MaxImageSide
	if maxSide <= 0 {
		maxSide = defaultMaxSide
	}

	detPath := filepath.Join(opts.ModelDir, spec.DetModel)
	recPath := filepath.Join(opts.ModelDir, spec.RecModel)

	pageBoxes, pageCrops, err := detectBatch(paths, detPath, detLimit, maxSide, opener)
	if err != nil {
		return nil, err
	}

	runtime.GC()
	debug.FreeOSMemory()

	results, scores, err := recognizeBatch(pageBoxes, pageCrops, recPath, opts.BatchSize, opener)
	if err != nil {
		return nil, err
	}

	for i, path := range paths {
		if !needsRotationRetry(results[i], scores[i], spec.Code) {
			continue
		}

		retried, err := retryRotated(path, results[i], scores[i], spec, detLimit, maxSide, opts.BatchSize, opts.ModelDir, opener)
		if err == nil && retried != nil {
			results[i] = retried
		}
	}

	return results, nil
}

// RecognizeBGR detects and recognizes text in a loaded BGR image.
func RecognizeBGR(img *BGR, spec ModelSpec, opts Options) ([]TextBox, error) {
	opener := opts.SessionOpener
	if opener == nil {
		opener = OpenORTSession
	}

	detLimit := opts.DetLimit
	if detLimit <= 0 {
		detLimit = defaultDetLimit
	}

	detPath := filepath.Join(opts.ModelDir, spec.DetModel)
	recPath := filepath.Join(opts.ModelDir, spec.RecModel)

	detSession, err := opener(detPath)
	if err != nil {
		return nil, err
	}

	boxes, crops, err := detectAndCrop(detSession, img, detLimit)
	detSession.Close()

	if err != nil {
		return nil, err
	}

	img.Pix = nil

	runtime.GC()
	debug.FreeOSMemory()

	results, _, err := recognizeBatch([][]Quad{boxes}, [][]*BGR{crops}, recPath, opts.BatchSize, opener)
	if err != nil {
		return nil, err
	}

	return results[0], nil
}

func detectBatch(paths []string, detPath string, detLimit, maxSide int, opener SessionOpener) ([][]Quad, [][]*BGR, error) {
	detSession, err := opener(detPath)
	if err != nil {
		return nil, nil, err
	}
	defer detSession.Close()

	allBoxes := make([][]Quad, len(paths))
	allCrops := make([][]*BGR, len(paths))

	for i, path := range paths {
		img, err := LoadImage(path, maxSide)
		if err != nil {
			return nil, nil, err
		}

		boxes, crops, err := detectAndCrop(detSession, img, detLimit)
		img.Pix = nil

		if err != nil {
			return nil, nil, err
		}

		allBoxes[i], allCrops[i] = boxes, crops
	}

	return allBoxes, allCrops, nil
}

func recognizeBatch(allBoxes [][]Quad, allCrops [][]*BGR, recPath string, batchSize int, opener SessionOpener) ([][]TextBox, [][]float64, error) {
	results := make([][]TextBox, len(allBoxes))
	scores := make([][]float64, len(allBoxes))

	hasAny := false

	for _, crops := range allCrops {
		if len(crops) > 0 {
			hasAny = true
			break
		}
	}

	if !hasAny {
		return results, scores, nil
	}

	recSession, err := opener(recPath)
	if err != nil {
		return nil, nil, err
	}
	defer recSession.Close()

	rec := NewRecognizer(recSession)

	for i, crops := range allCrops {
		if len(crops) == 0 {
			continue
		}

		recs, err := rec.RecognizeBatch(crops, batchSize)
		if err != nil {
			return nil, nil, err
		}

		allCrops[i] = nil
		boxes, boxScores := filterRecognized(allBoxes[i], recs)
		results[i], scores[i] = boxes, boxScores
	}

	return results, scores, nil
}

func filterRecognized(quads []Quad, recs []RecResult) ([]TextBox, []float64) {
	out := make([]TextBox, 0, len(recs))
	scores := make([]float64, 0, len(recs))

	for i, rr := range recs {
		if rr.Score >= defaultScoreFloor && strings.TrimSpace(rr.Text) != "" {
			out = append(out, TextBox{Text: rr.Text, Box: quadBounds(quads[i]), Score: rr.Score})
			scores = append(scores, rr.Score)
		}
	}

	return out, scores
}

func needsRotationRetry(boxes []TextBox, scores []float64, code string) bool {
	if len(boxes) == 0 {
		return true
	}

	mean, runes, tallRunes := orientationStats(boxes, scores)
	if mean < retryMeanScoreFloor || runes < 8 {
		return true
	}

	if !isVerticalScriptCode(code) && runes > 0 && float64(tallRunes) > 0.5*float64(runes) {
		return true
	}

	return false
}

func retryRotated(path string, base []TextBox, baseScores []float64, spec ModelSpec, detLimit, maxSide, batchSize int, modelDir string, opener SessionOpener) ([]TextBox, error) {
	img, err := LoadImage(path, maxSide)
	if err != nil {
		return nil, err
	}
	defer func() {
		img.Pix = nil

		runtime.GC()
		debug.FreeOSMemory()
	}()

	detPath := filepath.Join(modelDir, spec.DetModel)
	recPath := filepath.Join(modelDir, spec.RecModel)
	bestBoxes := base
	bestScore := orientationQuality(base, baseScores, spec.Code)
	initialScore := bestScore

	for _, turns := range []int{1, 3, 2} {
		rotated := img.Rotate(turns)

		detSession, err := opener(detPath)
		if err != nil {
			return nil, err
		}

		quads, crops, err := detectAndCrop(detSession, rotated, detLimit)
		detSession.Close()

		rotated.Pix = nil

		if err != nil || len(crops) == 0 {
			continue
		}

		res, sc, err := recognizeBatch([][]Quad{quads}, [][]*BGR{crops}, recPath, batchSize, opener)
		if err != nil {
			return nil, err
		}

		q := orientationQuality(res[0], sc[0], spec.Code)
		if q > bestScore {
			bestScore, bestBoxes = q, res[0]
			mean, runes, _ := orientationStats(res[0], sc[0])

			if len(res[0]) >= 4 && runes >= 12 && mean >= earlyStopMeanScore {
				break
			}
		}
	}

	if bestScore <= initialScore*1.15 {
		return nil, nil
	}

	return bestBoxes, nil
}

func orientationStats(boxes []TextBox, scores []float64) (float64, int, int) {
	var (
		sum              float64
		runes, tallRunes int
	)

	for i, b := range boxes {
		n := len([]rune(strings.TrimSpace(b.Text)))
		runes += n
		sum += scores[i]

		if b.Box[3]-b.Box[1] > 1.5*(b.Box[2]-b.Box[0]) {
			tallRunes += n
		}
	}

	if len(boxes) == 0 {
		return 0, 0, 0
	}

	return sum / float64(len(boxes)), runes, tallRunes
}

func orientationQuality(boxes []TextBox, scores []float64, code string) float64 {
	var total float64

	for i, b := range boxes {
		n := float64(len([]rune(strings.TrimSpace(b.Text))))
		w := scores[i] * n

		if !isVerticalScriptCode(code) && b.Box[3]-b.Box[1] > 1.5*(b.Box[2]-b.Box[0]) {
			w *= 0.25
		}

		total += w
	}

	return total
}

func isVerticalScriptCode(code string) bool {
	return code == "jpn" || code == "chi_sim" || code == "chi_tra"
}

func detectAndCrop(detSession Session, img *BGR, detLimit int) ([]Quad, []*BGR, error) {
	detInput, padTop := applyVerticalPadding(img)

	boxes, err := Detect(detSession, detInput, detLimit)
	if err != nil {
		return nil, nil, err
	}

	if padTop > 0 {
		boxes = unpadQuads(boxes, padTop, img.H)
	}

	sortQuads(boxes)

	crops := make([]*BGR, len(boxes))
	for i, q := range boxes {
		crops[i] = img.CropQuad(q)
	}

	return boxes, crops, nil
}

func unpadQuads(boxes []Quad, padTop, pageH int) []Quad {
	out := make([]Quad, 0, len(boxes))

	for _, q := range boxes {
		for k := range 4 {
			q[k][1] = math.Min(math.Max(q[k][1]-float64(padTop), 0), float64(pageH-1))
		}

		b := quadBounds(q)
		if b[2]-b[0] >= 2 && b[3]-b[1] >= 2 {
			out = append(out, q)
		}
	}

	return out
}

func quadBounds(q Quad) [4]float64 {
	x0, y0, x1, y1 := q[0][0], q[0][1], q[0][0], q[0][1]
	for _, p := range q[1:] {
		x0, y0 = math.Min(x0, p[0]), math.Min(y0, p[1])
		x1, y1 = math.Max(x1, p[0]), math.Max(y1, p[1])
	}

	return [4]float64{x0, y0, x1, y1}
}

func sortQuads(boxes []Quad) {
	sort.Slice(boxes, func(i, j int) bool {
		if boxes[i][0][1] != boxes[j][0][1] {
			return boxes[i][0][1] < boxes[j][0][1]
		}

		return boxes[i][0][0] < boxes[j][0][0]
	})

	for i := 0; i < len(boxes)-1; i++ {
		for j := i; j >= 0; j-- {
			if math.Abs(boxes[j+1][0][1]-boxes[j][0][1]) < 10 && boxes[j+1][0][0] < boxes[j][0][0] {
				boxes[j], boxes[j+1] = boxes[j+1], boxes[j]
			} else {
				break
			}
		}
	}
}
