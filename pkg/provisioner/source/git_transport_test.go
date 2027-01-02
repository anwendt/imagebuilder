package source

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
)

type gitFixtureResolver struct{}

func (gitFixtureResolver) LookupHost(context.Context, string) ([]string, error) {
	return []string{"93.184.216.34"}, nil
}

func TestGitTransportGuardsRedirectBeforeSecondRequest(t *testing.T) {
	hits := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits++
		http.Redirect(w, req, "https://127.0.0.1/private/info/refs?service=git-upload-pack", http.StatusFound)
	}))
	defer server.Close()
	base := server.Client()
	tr := base.Transport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	base.Transport = tr
	guard := publicGitTransport{client: base, resolver: gitFixtureResolver{}}
	endpoint, err := transport.NewEndpoint("https://git.example.com/repository.git")
	if err != nil {
		t.Fatal(err)
	}
	session, err := guard.NewUploadPackSession(endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	_, err = session.AdvertisedReferencesContext(context.Background())
	if err == nil || !strings.Contains(err.Error(), "raw IP") || hits != 1 {
		t.Fatalf("Git redirect guard: hits=%d error=%v", hits, err)
	}
}

func TestGitHTTPSRegistryUsesGuardedReadOnlyTransport(t *testing.T) {
	endpoint, err := transport.NewEndpoint("https://git.example.com/repository.git")
	if err != nil {
		t.Fatal(err)
	}
	registered, err := client.NewClient(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := registered.(publicGitTransport); !ok {
		t.Fatalf("unguarded HTTPS transport: %T", registered)
	}
	if _, err := registered.NewReceivePackSession(endpoint, nil); err == nil {
		t.Fatal("write session accepted")
	}
}
