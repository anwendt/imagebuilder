package vsphere

import (
	"context"
	"errors"
	"testing"

	"github.com/vmware/govmomi/vim25/soap"
	"github.com/vmware/govmomi/vim25/types"
)

type fakeFaultRT struct {
	calls   int
	expired bool
}

type fakeReq struct{}

func (fakeReq) Fault() *soap.Fault { return nil }

func (f *fakeFaultRT) RoundTrip(_ context.Context, _, _ soap.HasFault) error {
	f.calls++
	if f.expired {
		return soap.WrapVimFault(&types.NotAuthenticated{})
	}
	return nil
}

func TestReloginRoundTripperLogsInOnceAndRetries(t *testing.T) {
	rt := &fakeFaultRT{expired: true}
	logins := 0
	w := newReloginRoundTripper(rt, func(context.Context) error { logins++; rt.expired = false; return nil }, nil)
	if err := w.RoundTrip(context.Background(), fakeReq{}, fakeReq{}); err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if logins != 1 || rt.calls != 2 {
		t.Fatalf("logins=%d calls=%d, want 1 and 2", logins, rt.calls)
	}
}

func TestReloginRoundTripperReturnsOriginalErrorWhenLoginFails(t *testing.T) {
	rt := &fakeFaultRT{expired: true}
	w := newReloginRoundTripper(rt, func(context.Context) error { return errors.New("bad credentials") }, nil)
	err := w.RoundTrip(context.Background(), fakeReq{}, fakeReq{})
	if !isNotAuthenticated(err) {
		t.Fatalf("want NotAuthenticated, got %v", err)
	}
	if rt.calls != 1 {
		t.Fatalf("calls=%d, want 1 (no retry after failed login)", rt.calls)
	}
}

func TestSimulatorSessionExpiryTriggersRelogin(t *testing.T) {
	c, _, done := newGuardSimulatorClient(t, nil)
	defer done()
	ctx := context.Background()
	if err := c.HealthCheck(ctx); err != nil {
		t.Fatalf("health before expiry: %v", err)
	}
	// Logging out invalidates the server-side session, like an idle expiry.
	if err := c.vc.SessionManager.Logout(ctx); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if err := c.HealthCheck(ctx); err != nil {
		t.Fatalf("health after session expiry should re-login: %v", err)
	}
	us, err := c.vc.SessionManager.UserSession(ctx)
	if err != nil || us == nil {
		t.Fatalf("expected a live session after re-login: %v %v", us, err)
	}
}
