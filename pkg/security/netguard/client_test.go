package netguard

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type resolverFunc func(context.Context, string) ([]string, error)

func (f resolverFunc) LookupHost(ctx context.Context, host string) ([]string, error) {
	return f(ctx, host)
}

func publicResolver(_ context.Context, host string) ([]string, error) {
	if host == "private.example.com" {
		return []string{"10.0.0.5"}, nil
	}
	return []string{"93.184.216.34"}, nil
}

func fixtureClient(t *testing.T, handler http.Handler) (*http.Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	client := server.Client()
	tr := client.Transport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "93.184.216.34:443" {
			return nil, errors.New("dial received unchecked address")
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	client.Transport = tr
	return client, server
}

func TestPublicClientRejectsRedirectBeforeRequest(t *testing.T) {
	for _, target := range []string{"http://public.example.com/file", "https://127.0.0.1/file", "https://private.example.com/file", "https://token@public.example.com/file"} {
		t.Run(target, func(t *testing.T) {
			hits := 0
			base, _ := fixtureClient(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				hits++
				http.Redirect(w, req, target, http.StatusFound)
			}))
			// An existing permissive callback must not bypass the guard.
			base.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }
			client := PublicHTTPSClient(base, Options{Resolver: resolverFunc(publicResolver)})
			resp, err := client.Get("https://public.example.com/start")
			if resp != nil {
				resp.Body.Close()
			}
			if err == nil || hits != 1 {
				t.Fatalf("unsafe redirect: hits=%d error=%v", hits, err)
			}
		})
	}
}

func TestPublicClientAllowsPublicRedirectAndKeepsCallerPolicy(t *testing.T) {
	base, _ := fixtureClient(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/start" {
			http.Redirect(w, req, "https://cdn.example.com/file", http.StatusFound)
			return
		}
		io.WriteString(w, "fixture")
	}))
	client := PublicHTTPSClient(base, Options{Resolver: resolverFunc(publicResolver)})
	resp, err := client.Get("https://public.example.com/start")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "fixture" {
		t.Fatalf("body=%q err=%v", body, err)
	}
	base.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("caller policy") }
	client = PublicHTTPSClient(base, Options{Resolver: resolverFunc(publicResolver)})
	if _, err := client.Get("https://public.example.com/start"); err == nil || !strings.Contains(err.Error(), "caller policy") {
		t.Fatalf("caller policy lost: %v", err)
	}
}

func TestPublicClientBlocksDNSRebindingAtDial(t *testing.T) {
	lookups, dials := 0, 0
	resolver := resolverFunc(func(context.Context, string) ([]string, error) {
		lookups++
		if lookups == 1 {
			return []string{"93.184.216.34"}, nil
		}
		return []string{"169.254.169.254"}, nil
	})
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		dials++
		return nil, errors.New("unexpected dial")
	}
	client := PublicHTTPSClient(&http.Client{Transport: transport}, Options{Resolver: resolver})
	if _, err := client.Get("https://public.example.com/file"); err == nil || !strings.Contains(err.Error(), "blocked range") || dials != 0 {
		t.Fatalf("DNS rebinding: dials=%d error=%v", dials, err)
	}
}

func TestPublicClientRedirectLimit(t *testing.T) {
	hits := 0
	base, _ := fixtureClient(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits++
		http.Redirect(w, req, "/loop", http.StatusFound)
	}))
	client := PublicHTTPSClient(base, Options{Resolver: resolverFunc(publicResolver)})
	if _, err := client.Get("https://public.example.com/start"); err == nil || !strings.Contains(err.Error(), "limit") || hits != 10 {
		t.Fatalf("limit: hits=%d error=%v", hits, err)
	}
}

func TestPublicClientRejectsInvalidDNSAnswers(t *testing.T) {
	err := ValidatePublicHTTPSURL(context.Background(), "fixture", "https://public.example.com", Options{Resolver: resolverFunc(func(context.Context, string) ([]string, error) { return []string{"invalid"}, nil })})
	if err == nil {
		t.Fatal("invalid DNS answer accepted")
	}
}

func TestPublicClientPreservesExplicitProxyAndRejectsPrivateTarget(t *testing.T) {
	hits := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits++
		if req.Method != http.MethodConnect || req.Host != "public.example.com:443" {
			t.Errorf("unexpected proxy request: %s %s", req.Method, req.Host)
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyURL(proxyURL)
	client := PublicHTTPSClient(&http.Client{Transport: tr}, Options{Resolver: resolverFunc(publicResolver)})
	if _, err := client.Get("https://public.example.com/file"); err == nil || hits != 1 {
		t.Fatalf("explicit proxy not retained: hits=%d err=%v", hits, err)
	}
	if _, err := client.Get("https://private.example.com/file"); err == nil || hits != 1 {
		t.Fatalf("private target reached proxy: hits=%d err=%v", hits, err)
	}
}
