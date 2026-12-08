package httpsecurity

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// DecodeJSON reads one bounded JSON value and rejects unknown fields.
func DecodeJSON(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()

	var extra any

	return d.Decode(v) == nil && d.Decode(&extra) == io.EOF
}

// WriteJSON returns encoding errors before committing the response.
func WriteJSON(w http.ResponseWriter, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode JSON response: %w", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))

	return nil
}
