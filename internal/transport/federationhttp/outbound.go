package federationhttp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/federation"
	"github.com/savorum/savorum/internal/httpsecurity"
)

var errProviderDestination = errors.New("federation destination is outside the provider's allowed networks")

func (h *Handler) providerClient(id string) *http.Client {
	if client := h.privateClients[id]; client != nil {
		return client
	}

	return h.client
}

func newProviderClient(privateNetworks []netip.Prefix) *http.Client {
	privateNetworks = slices.Clone(privateNetworks)
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    5 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		MaxIdleConns:           16,
		IdleConnTimeout:        30 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("parse federation dial address: %w", err)
			}

			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, fmt.Errorf("resolve federation destination: %w", err)
			}

			for _, ip := range addresses {
				if !providerAddressAllowed(ip.Unmap(), privateNetworks) {
					return nil, errProviderDestination
				}
			}

			dialErr := errProviderDestination

			for _, ip := range addresses {
				// Dial the address just checked and let TLS verify the URL host.
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
				if err == nil {
					return conn, nil
				}

				dialErr = err
			}

			return nil, fmt.Errorf("dial federation destination: %w", dialErr)
		},
	}

	// Preserve custom CA roots without inheriting proxy or dialing hooks.
	if defaults, ok := http.DefaultTransport.(*http.Transport); ok && defaults.TLSClientConfig != nil {
		transport.TLSClientConfig = &tls.Config{RootCAs: defaults.TLSClientConfig.RootCAs, MinVersion: tls.VersionTLS12}
	}

	return &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 10 || !federation.SecureURL(r.URL.String()) {
				return errors.New("federation redirects require HTTPS and at most nine hops")
			}

			if r.Method == http.MethodPost && !strings.EqualFold(r.URL.Host, via[0].URL.Host) {
				return errors.New("federation POST redirect crosses origins")
			}

			r.Header.Del("Referer")

			return nil
		},
	}
}

func providerAddressAllowed(ip netip.Addr, privateNetworks []netip.Prefix) bool {
	if ip.Zone() != "" {
		return false
	}

	if !httpsecurity.NonPublicIP(ip.AsSlice()) {
		return true
	}

	return federation.PrivateEndpointAddress(ip) && slices.ContainsFunc(privateNetworks, func(network netip.Prefix) bool {
		return network.Contains(ip)
	})
}
