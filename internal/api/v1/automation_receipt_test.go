package v1

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/automation"
	"github.com/savorum/savorum/internal/idempotency"
)

type panicMarshaler struct{}

func (panicMarshaler) MarshalJSON() ([]byte, error) {
	return nil, errors.New("unkeyed request must not be marshaled")
}

type receiptRecorder struct {
	receipt idempotency.Receipt
	replay  string
}

func (r *receiptRecorder) FindIdempotency(_ context.Context, receipt idempotency.Receipt) (string, error) {
	r.receipt = receipt

	return r.replay, nil
}

func TestBeginAutomationReceiptSkipsMarshalWithoutKey(t *testing.T) {
	t.Parallel()

	ctx := access.SystemContext(context.Background())

	work, id, release, err := beginAutomationReceipt(ctx, nil, "import-job", "", panicMarshaler{})
	if err != nil || id != "" || work != ctx {
		t.Fatalf("unkeyed receipt = (%v, %q, %v), want passthrough", work, id, err)
	}

	release()
}

func TestBeginAutomationReceiptPreservesKeyedDigest(t *testing.T) {
	t.Parallel()

	request := automation.ImportInput{Kind: "text", Filename: "soup.txt", Data: []byte("salt")}

	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}

	wantDigest := sha256.Sum256(encoded)
	recorder := &receiptRecorder{replay: "job_existing"}
	coordinator := idempotency.New(recorder)

	_, id, release, err := beginAutomationReceipt(access.SystemContext(context.Background()), coordinator, "import-job", "retry-key", request)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	if id != "job_existing" {
		t.Fatalf("replay id = %q, want job_existing", id)
	}

	if recorder.receipt.Operation != "import-job" || recorder.receipt.Digest != hex.EncodeToString(wantDigest[:]) {
		t.Fatalf("recorded receipt = %+v", recorder.receipt)
	}
}
