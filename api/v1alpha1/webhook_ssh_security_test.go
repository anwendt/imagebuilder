package v1alpha1

import "testing"

func TestGuestAccessRejectsSSHCLIInput(t *testing.T) {
	for _, user := range []string{"-oProxyCommand=fixture", "user@other", "user\nother", "user other"} {
		access := &GuestAccessSpec{Protocol: "ssh", User: user, Host: "127.0.0.1", HostPort: 2222}
		if err := validateGuestAccess(OSSpec{Family: "linux"}, access, BuildModeLocal); err == nil {
			t.Fatalf("unsafe user accepted: %q", user)
		}
	}
	for _, user := range []string{"imagebuilder", "build-user", "_service", "machine$"} {
		access := &GuestAccessSpec{Protocol: "ssh", User: user, Host: "127.0.0.1", HostPort: 2222}
		if err := validateGuestAccess(OSSpec{Family: "linux"}, access, BuildModeLocal); err != nil {
			t.Fatalf("valid user %q: %v", user, err)
		}
	}
}
