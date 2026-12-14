package connect

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

// One issuer owns the enrolled hostname. Challenges must remain available
// while an order is waiting for the CA to call back.
type issuer struct {
	host, email    string
	cache          autocert.DirCache
	client         *acme.Client
	mu             sync.Mutex
	current, proof *tls.Certificate
	path, response string
	pending        chan struct{}
	retry          time.Time
	lastErr        error
	autoRenew      bool
	renewalTimer   *time.Timer
	stopRenewal    func() bool
	report         func(CertificateStatus)
}

func newIssuer(a Agent, host string) (*issuer, error) {
	i := &issuer{host: host, email: a.ACMEEmail, cache: autocert.DirCache(a.StateDirectory), client: a.acmeClient}
	if i.client == nil {
		i.client = &acme.Client{
			HTTPClient: &http.Client{
				Transport: &http.Transport{
					Proxy:           http.ProxyFromEnvironment,
					TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13},
				},
			},
		}
	}

	data, err := i.cache.Get(context.Background(), host)
	if err != nil && !errors.Is(err, autocert.ErrCacheMiss) {
		return nil, fmt.Errorf("read Connect certificate: %w", err)
	}

	if err == nil {
		pair, parseErr := tls.X509KeyPair(data, data)
		if parseErr == nil && pair.Leaf != nil && pair.Leaf.VerifyHostname(host) == nil && !time.Now().Before(pair.Leaf.NotBefore) {
			i.current = &pair
		}
	}

	return i, nil
}

func (i *issuer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	i.mu.Lock()
	path, body := i.path, i.response
	i.mu.Unlock()

	host := r.Host
	if h, port, err := net.SplitHostPort(host); err == nil && port == "80" {
		host = h
	}

	if r.Method != http.MethodGet || !strings.EqualFold(host, i.host) || path == "" || r.URL.Path != path {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write([]byte(body))
}

func (i *issuer) certificate(ctx context.Context, hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if hello.ServerName != i.host {
		return nil, errors.New("unregistered ACME host")
	}

	i.mu.Lock()
	if len(hello.SupportedProtos) == 1 && hello.SupportedProtos[0] == acme.ALPNProto {
		proof := i.proof
		i.mu.Unlock()

		if proof == nil {
			return nil, errors.New("no pending TLS challenge")
		}

		return proof, nil
	}

	current := i.current
	now := time.Now()

	usable := current != nil && now.Before(current.Leaf.NotAfter)
	if usable && !needsRenewal(current, now) {
		i.mu.Unlock()
		return current, nil
	}

	if i.pending == nil && !now.Before(i.retry) {
		i.pending = make(chan struct{})
		go i.refresh(ctx)
	}

	pending := i.pending
	lastErr := i.lastErr
	i.mu.Unlock()

	if usable {
		return current, nil
	}

	if pending == nil {
		if lastErr != nil {
			return nil, fmt.Errorf("connect issuance temporarily unavailable: %w", lastErr)
		}

		return nil, errors.New("connect issuance temporarily unavailable")
	}

	var helloDone <-chan struct{}
	if helloCtx := hello.Context(); helloCtx != nil {
		helloDone = helloCtx.Done()
	}

	select {
	case <-pending:
		i.mu.Lock()
		defer i.mu.Unlock()

		if i.current == nil || !time.Now().Before(i.current.Leaf.NotAfter) {
			if i.lastErr != nil {
				return nil, fmt.Errorf("connect certificate issuance failed: %w", i.lastErr)
			}

			return nil, errors.New("connect certificate issuance failed")
		}

		return i.current, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("cancel Connect certificate: %w", ctx.Err())
	case <-helloDone:
		return nil, fmt.Errorf("cancel Connect certificate: %w", hello.Context().Err())
	case <-time.After(2 * time.Minute):
		return nil, errors.New("connect issuance timed out")
	}
}

func (i *issuer) startRenewal(ctx context.Context, report func(CertificateStatus)) {
	i.mu.Lock()

	if i.stopRenewal != nil {
		i.stopRenewal()
	}

	i.report = report
	i.autoRenew = true
	i.stopRenewal = context.AfterFunc(ctx, i.cancelRenewalTimer)
	current := i.current
	i.scheduleRenewalLocked(ctx)
	i.mu.Unlock()

	if report != nil && current != nil && current.Leaf != nil {
		now := time.Now()
		if !now.Before(current.Leaf.NotBefore) && now.Before(current.Leaf.NotAfter) {
			report(CertificateStatus{Ready: true, NotAfter: current.Leaf.NotAfter})
		}
	}
}

func (i *issuer) cancelRenewalTimer() {
	i.mu.Lock()
	defer i.mu.Unlock()

	i.autoRenew = false
	if i.renewalTimer != nil {
		i.renewalTimer.Stop()
		i.renewalTimer = nil
	}
}

func (i *issuer) scheduleRenewalLocked(ctx context.Context) {
	if i.renewalTimer != nil {
		i.renewalTimer.Stop()
		i.renewalTimer = nil
	}

	if !i.autoRenew || ctx == nil || ctx.Err() != nil || i.current == nil {
		return
	}

	now := time.Now()

	delay := renewalDelay(i.current, now)
	if wait := time.Until(i.retry); wait > delay {
		delay = wait
	}

	i.renewalTimer = time.AfterFunc(delay, func() {
		i.triggerRenewal(ctx)
	})
}

func (i *issuer) triggerRenewal(ctx context.Context) {
	i.mu.Lock()
	defer i.mu.Unlock()

	if !i.autoRenew || ctx.Err() != nil || i.pending != nil || i.current == nil {
		return
	}

	now := time.Now()
	if now.Before(i.retry) || !needsRenewal(i.current, now) {
		i.scheduleRenewalLocked(ctx)
		return
	}

	i.pending = make(chan struct{})
	go i.refresh(ctx)
}

func renewalDelay(cert *tls.Certificate, now time.Time) time.Duration {
	lifetime := cert.Leaf.NotAfter.Sub(cert.Leaf.NotBefore)

	renewAt := cert.Leaf.NotAfter.Add(-lifetime / 3)
	if !now.Before(renewAt) {
		return 0
	}

	return renewAt.Sub(now)
}

func needsRenewal(cert *tls.Certificate, now time.Time) bool {
	return cert.Leaf.NotAfter.Sub(now) <= cert.Leaf.NotAfter.Sub(cert.Leaf.NotBefore)/3
}

func (i *issuer) refresh(ctx context.Context) {
	refreshCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	cert, err := i.order(refreshCtx)
	i.mu.Lock()

	if err == nil {
		i.current = cert
		i.lastErr = nil
	} else {
		i.lastErr = err
		i.retry = time.Now().Add(5 * time.Minute)
	}

	current := i.current
	report := i.report
	close(i.pending)
	i.pending = nil
	i.scheduleRenewalLocked(ctx)
	i.mu.Unlock()

	if ctx.Err() != nil || report == nil {
		return
	}

	if err == nil && cert != nil && cert.Leaf != nil {
		report(CertificateStatus{Ready: true, NotAfter: cert.Leaf.NotAfter})
	} else if err != nil && (current == nil || current.Leaf == nil || !time.Now().Before(current.Leaf.NotAfter)) {
		report(CertificateStatus{})
	}
}

func privatePEM(key *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("encode ACME key: %w", err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
}

func (i *issuer) account(ctx context.Context) error {
	if i.client.Key == nil {
		const name = "acme_account+key"

		data, err := i.cache.Get(ctx, name)
		if err != nil && !errors.Is(err, autocert.ErrCacheMiss) {
			return fmt.Errorf("read ACME account: %w", err)
		}

		var key *ecdsa.PrivateKey

		if err == nil {
			block, _ := pem.Decode(data)
			if block == nil {
				return errors.New("invalid ACME account")
			}

			key, err = x509.ParseECPrivateKey(block.Bytes)
			if err != nil {
				return fmt.Errorf("decode ACME account: %w", err)
			}
		}

		if key == nil || key.Curve != elliptic.P384() {
			key, err = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
			if err != nil {
				return fmt.Errorf("generate ACME account: %w", err)
			}

			encoded, err := privatePEM(key)
			if err != nil {
				return err
			}

			if err = i.cache.Put(ctx, name, encoded); err != nil {
				return fmt.Errorf("persist ACME account: %w", err)
			}
		}

		i.client.Key = key
	}

	account := &acme.Account{}
	if i.email != "" {
		account.Contact = []string{"mailto:" + i.email}
	}

	if _, err := i.client.Register(ctx, account, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return fmt.Errorf("register ACME account: %w", err)
	}

	return nil
}

func (i *issuer) order(ctx context.Context) (*tls.Certificate, error) {
	if err := i.account(ctx); err != nil {
		return nil, err
	}

	order, err := i.client.AuthorizeOrder(ctx, acme.DomainIDs(i.host))
	if err != nil {
		return nil, fmt.Errorf("order Connect certificate: %w", err)
	}

	for _, url := range order.AuthzURLs {
		auth, err := i.client.GetAuthorization(ctx, url)
		if err != nil {
			return nil, fmt.Errorf("read ACME authorization: %w", err)
		}

		if auth.Identifier.Type != "dns" || auth.Identifier.Value != i.host || auth.Wildcard {
			return nil, errors.New("unexpected ACME authorization")
		}

		if auth.Status == acme.StatusValid {
			continue
		}

		if err = i.authorize(ctx, url, auth); err != nil {
			return nil, err
		}
	}

	ready, err := i.client.WaitOrder(ctx, order.URI)
	if err != nil {
		return nil, fmt.Errorf("wait for ACME order: %w", err)
	}

	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate Connect certificate key: %w", err)
	}

	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: []string{i.host}}, key)
	if err != nil {
		return nil, fmt.Errorf("create Connect CSR: %w", err)
	}

	chain, _, err := i.client.CreateOrderCert(ctx, ready.FinalizeURL, csr, true)
	if err != nil {
		return nil, fmt.Errorf("finalize Connect certificate: %w", err)
	}

	encoded, err := privatePEM(key)
	if err != nil {
		return nil, err
	}

	for _, der := range chain {
		encoded = append(encoded, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}

	cert, err := tls.X509KeyPair(encoded, encoded)
	if err != nil || cert.Leaf == nil || cert.Leaf.VerifyHostname(i.host) != nil || time.Now().Before(cert.Leaf.NotBefore) || !time.Now().Before(cert.Leaf.NotAfter) {
		return nil, errors.New("invalid issued Connect certificate")
	}

	if err = i.cache.Put(ctx, i.host, encoded); err != nil {
		return nil, fmt.Errorf("persist Connect certificate: %w", err)
	}

	return &cert, nil
}

func (i *issuer) authorize(ctx context.Context, url string, auth *acme.Authorization) error {
	for _, challenge := range auth.Challenges {
		switch challenge.Type {
		case "http-01":
			response, err := i.client.HTTP01ChallengeResponse(challenge.Token)
			if err != nil {
				return fmt.Errorf("create HTTP challenge: %w", err)
			}

			i.mu.Lock()
			i.path, i.response = i.client.HTTP01ChallengePath(challenge.Token), response
			i.mu.Unlock()
		case "tls-alpn-01":
			key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
			if err != nil {
				return fmt.Errorf("generate TLS challenge key: %w", err)
			}

			cert, err := i.client.TLSALPN01ChallengeCert(challenge.Token, i.host, acme.WithKey(key))
			if err != nil {
				return fmt.Errorf("create TLS challenge: %w", err)
			}

			i.mu.Lock()
			i.proof = &cert
			i.mu.Unlock()
		default:
			continue
		}

		defer func() { i.mu.Lock(); i.path, i.response, i.proof = "", "", nil; i.mu.Unlock() }()

		if _, err := i.client.Accept(ctx, challenge); err != nil {
			return fmt.Errorf("accept ACME challenge: %w", err)
		}

		if _, err := i.client.WaitAuthorization(ctx, url); err != nil {
			return fmt.Errorf("wait for ACME authorization: %w", err)
		}

		return nil
	}

	return errors.New("no supported ACME challenge")
}
