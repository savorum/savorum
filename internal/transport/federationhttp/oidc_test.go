package federationhttp

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/federation"
	"github.com/savorum/savorum/internal/httpsecurity"

	jose "github.com/go-jose/go-jose/v4"
)

func TestOIDCCodePKCEAndTokenValidation(t *testing.T) {
	for _, scenario := range []string{"valid", "connect", "wrong_nonce", "wrong_audience", "wrong_issuer", "expired", "future_nbf", "wrong_azp", "unsigned"} {
		t.Run(scenario, func(t *testing.T) {
			key, e := rsa.GenerateKey(rand.Reader, 2048)
			if e != nil {
				t.Fatal(e)
			}

			var issuer, nonce, challenge string

			origin := "https://recipes.example"
			if scenario == "connect" {
				origin = "https://acorn-apple-basil-basket.connect.test"
			}

			provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")

				switch r.URL.Path {
				case "/.well-known/openid-configuration":
					if err := json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}}); err != nil {
						t.Error(err)
					}
				case "/keys":
					if err := json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "key", Algorithm: "RS256", Use: "sig"}}}); err != nil {
						t.Error(err)
					}
				case "/token":
					if r.ParseForm() != nil {
						t.Error("bad exchange form")
					}

					sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
					if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != origin+"/api/v1/auth/oidc/callback" {
						t.Error("PKCE or exact redirect absent")
					}

					claims := map[string]any{"iss": issuer, "sub": "opaque-subject", "aud": "client", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": nonce, "email": "existing@example.com"}

					switch scenario {
					case "wrong_nonce":
						claims["nonce"] = "different"
					case "wrong_audience":
						claims["aud"] = "other-client"
					case "wrong_issuer":
						claims["iss"] = "https://evil.example"
					case "expired":
						claims["exp"] = time.Now().Add(-time.Hour).Unix()
					case "future_nbf":
						claims["nbf"] = time.Now().Add(time.Hour).Unix()
					case "wrong_azp":
						claims["azp"] = "other-client"
					}

					signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "key"}}, nil)
					if e != nil {
						t.Error(e)
						return
					}

					payload, e := json.Marshal(claims)
					if e != nil {
						t.Error(e)
						return
					}

					signed, e := signer.Sign(payload)
					if e != nil {
						t.Error(e)
						return
					}

					raw, e := signed.CompactSerialize()
					if e != nil {
						t.Error(e)
						return
					}

					if scenario == "unsigned" {
						raw = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + "." + base64.RawURLEncoding.EncodeToString(payload) + "."
					}

					if err := json.NewEncoder(w).Encode(map[string]any{"access_token": "discarded", "token_type": "Bearer", "id_token": raw}); err != nil {
						t.Error(err)
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer provider.Close()

			issuer = provider.URL
			h, f := testHandler(t, federation.Provider{ID: "oidc", Kind: "oidc", DisplayName: "Work", OIDC: &federation.OIDCConfig{Issuer: issuer, ClientID: "client"}})
			h.client = provider.Client()

			var handler http.Handler = h
			if scenario == "connect" {
				handler = httpsecurity.ConnectTransport(httpsecurity.NewHandler(h, httpsecurity.Options{ListenAddress: "0.0.0.0:8080", ConnectOrigin: origin, ApplicationOrigin: func(context.Context) (string, error) { return "https://recipes.example", nil }}))
			}

			start := httptest.NewRequestWithContext(t.Context(), http.MethodPost, origin+"/api/v1/auth/oidc/login", strings.NewReader(`{}`))
			start.Header.Set("Origin", origin)

			w := httptest.NewRecorder()
			handler.ServeHTTP(w, start)

			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}

			var body map[string]string
			if json.Unmarshal(w.Body.Bytes(), &body) != nil {
				t.Fatal("bad authorization response")
			}

			auth, e := url.Parse(body["authorization_url"])
			if e != nil {
				t.Fatal(e)
			}

			q := auth.Query()
			nonce = q.Get("nonce")

			challenge = q.Get("code_challenge")
			if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || nonce == "" || q.Get("state") == "" {
				t.Fatal(q)
			}

			callback := httptest.NewRequestWithContext(t.Context(), http.MethodGet, origin+"/api/v1/auth/oidc/callback?code=code&state="+q.Get("state"), nil)
			callback.AddCookie(w.Result().Cookies()[0])

			result := httptest.NewRecorder()
			handler.ServeHTTP(result, callback)

			if scenario == "valid" || scenario == "connect" {
				if result.Code != 303 || len(f.subjects) != 1 || f.subjects[0] != "oidc:opaque-subject" {
					t.Fatal(result.Code, result.Body.String(), f.subjects)
				}

				replay := httptest.NewRecorder()
				handler.ServeHTTP(replay, callback)

				if replay.Code != 401 {
					t.Fatal("callback replay accepted")
				}
			} else if result.Code != 401 || len(f.subjects) != 0 {
				t.Fatalf("invalid token accepted: %d %v", result.Code, f.subjects)
			}
		})
	}
}

func TestOIDCGroupClaimPaths(t *testing.T) {
	claims := json.RawMessage(`{"organization":{"groups":["cooks","readers"]},"groups":["unconfigured-admin"],"malformed":[123]}`)

	groups, err := claimGroups(claims, "organization.groups")
	if err != nil || len(groups) != 2 || groups[0] != "cooks" {
		t.Fatal(groups, err)
	}

	groups, err = claimGroups(claims, "")
	if err != nil || len(groups) != 0 {
		t.Fatal("unconfigured groups trusted", groups, err)
	}

	if _, err := claimGroups(claims, "malformed"); err == nil {
		t.Fatal("non-string group trusted")
	}
}

func TestOIDCRejectsPlaintextDiscoveryEndpoints(t *testing.T) {
	var issuer string

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		//nolint:gosec // Deliberately insecure fixture endpoint, not a credential.
		if err := json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": "http://insecure.example/token", "jwks_uri": issuer + "/keys"}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	issuer = server.URL
	p := federation.Provider{ID: "oidc", Kind: "oidc", DisplayName: "SSO", OIDC: &federation.OIDCConfig{Issuer: issuer, ClientID: "client"}}
	h, _ := testHandler(t, p)

	h.client = server.Client()
	if _, _, err := h.oidcClient(t.Context(), p); err == nil {
		t.Fatal("plaintext token endpoint accepted")
	}
}

func TestOIDCDiscoveryRedirectRequiresApprovalForEachPrivateNetwork(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}

	var requests atomic.Int32

	destination := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")

		issuerURL := r.URL.Query().Get("issuer")
		if err := json.NewEncoder(w).Encode(map[string]string{
			"issuer": issuerURL, "authorization_endpoint": issuerURL + "/authorize",
			"token_endpoint": issuerURL + "/token", "jwks_uri": issuerURL + "/keys",
		}); err != nil {
			t.Error(err)
		}
	}))
	_ = destination.Listener.Close()
	destination.Listener = listener

	destination.StartTLS()
	defer destination.Close()

	issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL+"/discovery?issuer="+url.QueryEscape("https://"+r.Host), http.StatusFound)
	}))
	defer issuer.Close()

	rootCAs := x509.NewCertPool()
	rootCAs.AddCert(issuer.Certificate())
	rootCAs.AddCert(destination.Certificate())

	for _, tc := range []struct {
		name     string
		networks []netip.Prefix
		want     int32
	}{
		{name: "default denies private issuer"},
		{name: "issuer cannot redirect outside its network", networks: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}},
		{name: "explicitly approved redirect", networks: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := federation.Provider{
				ID: "oidc", Kind: "oidc", DisplayName: "SSO", PrivateNetworks: tc.networks,
				OIDC: &federation.OIDCConfig{Issuer: issuer.URL, ClientID: "client"},
			}
			h, _ := testHandler(t, p)

			transport, ok := h.providerClient(p.ID).Transport.(*http.Transport)
			if !ok {
				t.Fatal("provider does not use an HTTP transport")
			}

			transport.TLSClientConfig = &tls.Config{RootCAs: rootCAs, MinVersion: tls.VersionTLS12}
			defer transport.CloseIdleConnections()

			before := requests.Load()

			_, _, err := h.oidcClient(t.Context(), p)
			if tc.want == 0 && !errors.Is(err, errProviderDestination) || tc.want == 1 && err != nil {
				t.Fatalf("discovery returned %v", err)
			}

			if reached := requests.Load() - before; reached != tc.want {
				t.Fatalf("redirect destination received %d requests, want %d", reached, tc.want)
			}
		})
	}
}

func TestPrivateNetworkConfigRejectsOversizedOrNonPrivateCIDRs(t *testing.T) {
	t.Parallel()

	provider := func(networks ...string) federation.Config {
		prefixes := make([]netip.Prefix, 0, len(networks))
		for _, raw := range networks {
			prefixes = append(prefixes, netip.MustParsePrefix(raw))
		}

		return federation.Config{Providers: []federation.Provider{{
			ID: "oidc", Kind: "oidc", DisplayName: "SSO", PrivateNetworks: prefixes,
			OIDC: &federation.OIDCConfig{Issuer: "https://idp.internal", ClientID: "client"},
		}}}
	}

	if err := provider("10.0.0.0/8", "172.16.0.0/12", "192.168.1.0/24", "100.64.0.0/10", "127.0.0.1/32", "fd00::/8", "::1/128").Validate(); err != nil {
		t.Fatalf("valid private_networks rejected: %v", err)
	}

	for _, bad := range []string{
		"10.0.0.0/7",
		"192.168.0.0/15",
		"fc00::/6",
		"169.254.0.0/16",
		"10.0.0.1/8",
		"::ffff:10.0.0.0/104",
	} {
		if err := provider(bad).Validate(); err == nil {
			t.Errorf("private_networks accepted invalid CIDR %s", bad)
		}
	}
}
