package paddleocr

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	recHeight        = 48
	recBaseWidth     = 320
	recMaxWidth      = 2048
	defaultBatchSize = 6
	maxBatchCols     = 6 * 512
)

// RecResult holds the decoded text and mean confidence of one text crop.
type RecResult struct {
	Text  string
	Score float64
}

// Recognizer runs CTC text recognition against an ONNX recognizer session.
type Recognizer struct {
	s    Session
	dict []string
}

// NewRecognizer initializes a recognizer using the character dictionary stored
// in the model's custom metadata.
func NewRecognizer(s Session) *Recognizer {
	dict := []string{""}

	for line := range strings.SplitSeq(s.Metadata("character"), "\n") {
		dict = append(dict, strings.TrimRight(line, "\r"))
	}

	dict = append(dict, " ")

	return &Recognizer{s: s, dict: dict}
}

// RecognizeBatch recognizes text crops in width-capped, aspect-ratio-sorted batches.
func (r *Recognizer) RecognizeBatch(crops []*BGR, batchSize int) ([]RecResult, error) {
	if len(crops) == 0 {
		return nil, nil
	}

	if batchSize <= 0 {
		batchSize = defaultBatchSize
	}

	indices := make([]int, len(crops))
	ratios := make([]float64, len(crops))

	for i, c := range crops {
		indices[i] = i
		ratios[i] = float64(c.W) / math.Max(float64(c.H), 1)
	}

	sort.Slice(indices, func(i, j int) bool { return ratios[indices[i]] < ratios[indices[j]] })

	results := make([]RecResult, len(crops))

	var batchBuf []float32

	for start := 0; start < len(indices); {
		end, width := selectBatchWindow(indices, ratios, start, batchSize)
		batchIndices := indices[start:end]
		batchBuf = fillRecBatch(batchBuf, crops, batchIndices, ratios, width)

		ids, probs, batch, steps, err := r.s.RunCTC(batchBuf, []int64{int64(len(batchIndices)), 3, recHeight, int64(width)})
		if err != nil {
			return nil, fmt.Errorf("run recognizer: %w", err)
		}

		for bi, origIdx := range batchIndices {
			if bi < batch {
				off := bi * steps
				results[origIdx] = r.decodeCTC(ids[off:off+steps], probs[off:off+steps])
			}
		}

		start = end
	}

	return results, nil
}

func selectBatchWindow(indices []int, ratios []float64, start, batchSize int) (int, int) {
	end := min(start+batchSize, len(indices))
	width := int(math.Ceil(recHeight * math.Max(float64(recBaseWidth)/recHeight, ratios[indices[end-1]])))
	width = min(max(width, 1), recMaxWidth)

	for end-start > 1 && (end-start)*width > maxBatchCols {
		end--
		width = int(math.Ceil(recHeight * math.Max(float64(recBaseWidth)/recHeight, ratios[indices[end-1]])))
		width = min(max(width, 1), recMaxWidth)
	}

	return end, width
}

func fillRecBatch(buf []float32, crops []*BGR, batchIndices []int, ratios []float64, width int) []float32 {
	plane := recHeight * width
	size := len(batchIndices) * 3 * plane

	if cap(buf) < size {
		buf = make([]float32, size)
	} else {
		buf = buf[:size]
		clear(buf)
	}

	for bi, idx := range batchIndices {
		rw := min(max(int(math.Ceil(recHeight*ratios[idx])), 1), width)
		base := bi * 3 * plane

		crops[idx].sampleLinear(rw, recHeight, func(x, y, c int, v float32) {
			buf[base+c*plane+y*width+x] = (v/255.0 - 0.5) / 0.5
		})
	}

	return buf
}

func (r *Recognizer) decodeCTC(ids []int32, probs []float32) RecResult {
	var (
		b     strings.Builder
		sum   float64
		count int
		prev  int32 = -1
	)

	for i, best := range ids {
		if best > 0 && best != prev && int(best) < len(r.dict) {
			b.WriteString(r.dict[best])

			sum += float64(probs[i])
			count++
		}

		prev = best
	}

	if count == 0 {
		return RecResult{}
	}

	return RecResult{Text: b.String(), Score: sum / float64(count)}
}
