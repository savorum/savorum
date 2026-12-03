package backupstream_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/savorum/savorum/internal/hosting/backupstream"
)

// Cloud signs a collection token valid for two minutes from its own clock, and
// Core checks it against Core's clock, which may differ by up to 30 seconds.
func TestCollectionTokensFromASkewedCloudClock(t *testing.T) {
	for name, test := range map[string]struct {
		cloudAhead time.Duration
		accepted   bool
	}{
		"ahead within the skew":           {29 * time.Second, true},
		"ahead beyond the skew":           {31 * time.Second, false},
		"behind, expired within the skew": {-(2*time.Minute + 29*time.Second), true},
		"behind, expired beyond the skew": {-(2*time.Minute + 31*time.Second), false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			path := backupstream.IncrementalPath + "?max_bytes=16777216"
			signed := f.now.Add(test.cloudAhead)
			token := f.token(t, func(c *jwt.Claims, _ *string) {
				c.Subject = http.MethodPost + " " + path
				c.IssuedAt = jwt.NewNumericDate(signed)
				c.Expiry = jwt.NewNumericDate(signed.Add(2 * time.Minute))
			})

			response := f.request(t, http.MethodPost, path, token)
			if !test.accepted {
				if response.Code != http.StatusUnauthorized {
					t.Fatalf("a token from a Cloud clock %v ahead was accepted: %d", test.cloudAhead, response.Code)
				}

				return
			}

			if response.Code != http.StatusAccepted {
				t.Fatalf("a token from a Cloud clock %v ahead was refused: %d %s", test.cloudAhead, response.Code, response.Body.String())
			}

			var started struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &started); err != nil {
				t.Fatal(err)
			}

			f.incrementalRequest(t, http.MethodDelete, backupstream.IncrementalPath+"/"+started.ID)
		})
	}
}
