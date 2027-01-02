package netguard

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

// PublicHTTPSClient copies a client and enforces the public-source policy on
// every request and redirect. Explicitly configured proxies are trusted egress
// gateways: they must enforce destination policy on their own DNS resolution.
// Custom RoundTrippers are trusted caller code; standard transports additionally
// pin direct connections to checked IPs while retaining TLS hostname validation.
func PublicHTTPSClient(client *http.Client, opts Options) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	clone := *client
	base := clone.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	opts.AllowUnresolved = false
	clone.Transport = publicTransport{base: base, opts: opts}
	previous := clone.CheckRedirect
	clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("source redirect limit exceeded")
		}
		if err := ValidatePublicHTTPSURL(req.Context(), "source redirect", req.URL.String(), opts); err != nil {
			return err
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &clone
}

type publicTransport struct {
	base http.RoundTripper
	opts Options
}

func (t publicTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := ValidatePublicHTTPSURL(req.Context(), "source request", req.URL.String(), t.opts); err != nil {
		return nil, err
	}
	base, ok := t.base.(*http.Transport)
	if !ok {
		return t.base.RoundTrip(req)
	}
	// Each source request gets its own transport so proxy decisions, DNS policy
	// and connection pools cannot leak between concurrent build configurations.
	transport := base.Clone()
	transport.DisableKeepAlives = true
	if base.Proxy != nil {
		proxy, err := base.Proxy(req)
		if err != nil {
			return nil, fmt.Errorf("resolve source proxy: %w", err)
		}
		transport.Proxy = http.ProxyURL(proxy)
		if proxy != nil {
			return transport.RoundTrip(req)
		}
	}
	//lint:ignore SA1019 Clear the legacy callback too so it cannot bypass checked dialing.
	transport.DialTLS = nil
	transport.DialTLSContext = nil
	dial := base.DialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("parse source connection: %w", err)
		}
		ips, err := resolveAllowedHost(ctx, "source connection", host, t.opts)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range ips {
			conn, err := dial(ctx, network, net.JoinHostPort(ip, port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		return nil, fmt.Errorf("connect to checked source address: %w", lastErr)
	}
	return transport.RoundTrip(req)
}
