package hosting

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/savorum/savorum/internal/resource"
)

func TestOperatorMemoryRefusalIsRecoverable(t *testing.T) {
	w := httptest.NewRecorder()
	operatorError(w, resource.ErrMemory)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", w.Code)
	}
}
