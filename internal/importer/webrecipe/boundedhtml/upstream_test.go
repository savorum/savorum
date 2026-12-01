package boundedhtml

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTreeBuilderTracksTheLinkedHTMLModule(t *testing.T) {
	t.Parallel()

	output, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "golang.org/x/net").Output()
	if err != nil {
		t.Fatalf("locate golang.org/x/net module directory: %v", err)
	}

	dir := strings.TrimSpace(string(output))
	if dir == "" {
		t.Fatal("golang.org/x/net module directory is empty")
	}

	for name, want := range upstreamChecksums {
		data, err := os.ReadFile(filepath.Join(dir, "html", name))
		if err != nil {
			t.Fatalf("read upstream html/%s: %v", name, err)
		}

		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("upstream html/%s changed (%s != %s); audit changes as README.md describes and update upstreamChecksums", name, got, want)
		}
	}
}
