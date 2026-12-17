package vsphere

import (
	"context"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/vmware/govmomi/session"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/soap"
	"github.com/vmware/govmomi/vim25/types"
)

// reloginRoundTripper keeps the SOAP session alive for a long-running
// provider. vCenter expires idle sessions; govmomi's own keepalive only pings
// and stops on the first error, so a provider that outlives its session would
// report NotAuthenticated forever. On a NotAuthenticated fault the wrapper logs
// in again with the configured credentials and retries the call once.
type reloginRoundTripper struct {
	soap.RoundTripper
	login func(ctx context.Context) error
	log   *slog.Logger
	mu    sync.Mutex
	// generation counts successful logins so that concurrent callers that all
	// failed with the same expired session log in only once.
	generation uint64
}

func newReloginRoundTripper(rt soap.RoundTripper, login func(ctx context.Context) error, log *slog.Logger) *reloginRoundTripper {
	if log == nil {
		log = slog.Default()
	}
	return &reloginRoundTripper{RoundTripper: rt, login: login, log: log}
}

func (r *reloginRoundTripper) RoundTrip(ctx context.Context, req, res soap.HasFault) error {
	r.mu.Lock()
	gen := r.generation
	r.mu.Unlock()
	err := r.RoundTripper.RoundTrip(ctx, req, res)
	if err == nil || !isNotAuthenticated(err) || isLoginRequest(req) {
		return err
	}
	r.mu.Lock()
	if r.generation == gen {
		r.log.Warn("vCenter session expired, logging in again")
		if lerr := r.login(ctx); lerr != nil {
			r.mu.Unlock()
			r.log.Error("vCenter re-login failed", slog.String("error", lerr.Error()))
			return err
		}
		r.generation++
	}
	r.mu.Unlock()
	return r.RoundTripper.RoundTrip(ctx, req, res)
}

func isLoginRequest(req soap.HasFault) bool {
	switch req.(type) {
	case *methods.LoginBody, *methods.LoginByTokenBody:
		return true
	}
	return false
}

func isNotAuthenticated(err error) bool {
	var fault types.BaseMethodFault
	switch {
	case soap.IsSoapFault(err):
		fault, _ = soap.ToSoapFault(err).VimFault().(types.BaseMethodFault)
	case soap.IsVimFault(err):
		fault = soap.ToVimFault(err)
	}
	_, ok := fault.(*types.NotAuthenticated)
	return ok
}

// sessionCheckInterval is well below vCenter's default idle timeout (30 min).
const sessionCheckInterval = 2 * time.Minute

// ensureSession logs in again when vCenter no longer knows the session.
// Property reads report an expired session inside the response (not as a
// transport error), so the round tripper cannot see it; this check can.
func ensureSession(ctx context.Context, sm *session.Manager, user *url.Userinfo, log *slog.Logger) error {
	us, err := sm.UserSession(ctx)
	if err != nil {
		return err
	}
	if us != nil {
		return nil
	}
	log.Warn("vCenter session expired, logging in again")
	return sm.Login(ctx, user)
}

// keepSessionAlive checks the session periodically until ctx ends.
func keepSessionAlive(ctx context.Context, check func(context.Context) error, log *slog.Logger) {
	t := time.NewTicker(sessionCheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := check(ctx); err != nil {
				log.Error("vCenter session check failed", slog.String("error", err.Error()))
			}
		}
	}
}
