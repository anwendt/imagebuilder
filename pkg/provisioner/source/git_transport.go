package source

import (
	"fmt"
	"net/http"

	"github.com/anwendt/imagebuilder/pkg/security/netguard"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

func init() {
	// go-git selects transports through a process-wide registry. Install one
	// immutable adapter at startup; never replace it per build or mutate shared
	// clients. Proxy and auth configuration stay scoped to each session.
	client.InstallProtocol("https", publicGitTransport{})
}

type publicGitTransport struct {
	client   *http.Client
	resolver netguard.Resolver
}

func (t publicGitTransport) NewUploadPackSession(endpoint *transport.Endpoint, auth transport.AuthMethod) (transport.UploadPackSession, error) {
	if endpoint.Protocol != "https" || endpoint.InsecureSkipTLS || len(endpoint.ClientCert) != 0 || len(endpoint.ClientKey) != 0 || len(endpoint.CaBundle) != 0 {
		return nil, fmt.Errorf("git sources require verified public HTTPS")
	}
	base := http.DefaultTransport.(*http.Transport)
	if t.client != nil && t.client.Transport != nil {
		var ok bool
		base, ok = t.client.Transport.(*http.Transport)
		if !ok {
			return nil, fmt.Errorf("git source client requires an HTTP transport")
		}
	}
	tr := base.Clone()
	// Do not inherit process-wide proxies. ExpandOptions selected the proxy
	// for this build; noProxy has already been applied there.
	tr.Proxy = nil
	if endpoint.Proxy.URL != "" {
		proxy, err := endpoint.Proxy.FullURL()
		if err != nil {
			return nil, fmt.Errorf("configure git source proxy: %w", err)
		}
		tr.Proxy = http.ProxyURL(proxy)
	}
	configured := http.Client{Transport: tr}
	if t.client != nil {
		configured = *t.client
		configured.Transport = tr
	}
	guarded := netguard.PublicHTTPSClient(&configured, netguard.Options{Resolver: t.resolver})
	copy := *endpoint
	// The guarded transport already owns proxy configuration. Prevent go-git
	// from replacing it with an unguarded *http.Transport for this session.
	copy.Proxy = transport.ProxyOptions{}
	return githttp.NewClient(guarded).NewUploadPackSession(&copy, auth)
}

func (publicGitTransport) NewReceivePackSession(*transport.Endpoint, transport.AuthMethod) (transport.ReceivePackSession, error) {
	return nil, fmt.Errorf("git provisioner sources are read-only")
}
