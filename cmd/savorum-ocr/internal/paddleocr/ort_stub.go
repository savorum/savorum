//go:build !cgo || !onnxruntime

package paddleocr

// OpenORTSession returns ErrUnavailable when the binary was built without ONNX Runtime.
func OpenORTSession(string) (Session, error) {
	return nil, ErrUnavailable
}
