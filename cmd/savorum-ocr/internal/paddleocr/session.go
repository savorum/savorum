package paddleocr

import "errors"

// ErrUnavailable reports that ONNX Runtime support was not compiled into the binary.
var ErrUnavailable = errors.New("ONNX Runtime support is not compiled into this binary")

// Session abstracts a single-input, single-output ONNX inference session.
type Session interface {
	Run(in []float32, shape []int64) ([]float32, []int64, error)
	RunCTC(in []float32, shape []int64) (ids []int32, probs []float32, batch, steps int, err error)
	Metadata(key string) string
	Close()
}

// SessionOpener opens an ONNX model at path.
type SessionOpener func(path string) (Session, error)
