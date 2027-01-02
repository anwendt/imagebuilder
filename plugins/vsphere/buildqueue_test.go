package vsphere

import (
	"context"
	"testing"

	"github.com/anwendt/imagebuilder/pkg/plugin/platform"
)

func TestActiveBuildVMWithSimulator(t *testing.T) {
	c, _, done := newGuardSimulatorClient(t, nil)
	defer done()
	ctx := context.Background()
	finder, err := c.vmFinder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := c.ensureBuildFolder(ctx, finder)
	if err != nil {
		t.Fatal(err)
	}
	// Without a build network (DHCP) builds do not share an address.
	if got, err := c.activeBuildVM(ctx, finder, "imagebuilder-own"); err != nil || got != "" {
		t.Fatalf("no build network: %q %v", got, err)
	}
	c.cfg.buildNet = &buildNetwork{Address: "10.0.0.9", Prefix: 24}
	other := createSimulatorBuildVM(t, c, folder, "imagebuilder-other-1")
	// A powered-off VM does not hold the address.
	if got, _ := c.activeBuildVM(ctx, finder, "imagebuilder-own"); got != "" {
		t.Fatalf("powered-off VM must not block, got %q", got)
	}
	task, err := other.PowerOn(ctx)
	if err == nil {
		err = task.Wait(ctx)
	}
	if err != nil {
		t.Skipf("simulator cannot power on: %v", err)
	}
	if got, err := c.activeBuildVM(ctx, finder, "imagebuilder-own"); err != nil || got != "imagebuilder-other-1" {
		t.Fatalf("running build VM must block: %q %v", got, err)
	}
	// The build's own VM never blocks itself.
	if got, _ := c.activeBuildVM(ctx, finder, "imagebuilder-other-1"); got != "" {
		t.Fatalf("own VM must not block, got %q", got)
	}
}

func TestStartOnceDoesNotRememberQueuedState(t *testing.T) {
	forgetStart("b-queue")
	calls := 0
	for i := 0; i < 2; i++ {
		s, err := startOnce("b-queue", func() (*vsphereRemoteBuildState, error) {
			calls++
			return &vsphereRemoteBuildState{Phase: platform.RemoteBuildPhasePending, Message: "Queued"}, nil
		})
		if err != nil || s.Phase != platform.RemoteBuildPhasePending {
			t.Fatalf("%v %v", s, err)
		}
	}
	if calls != 2 {
		t.Fatalf("a queued start must be retried, calls = %d", calls)
	}
	forgetStart("b-queue")
}
