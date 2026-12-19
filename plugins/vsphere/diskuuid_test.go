package vsphere

import (
	"context"
	"testing"

	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

func TestDiskEnableUUIDSet(t *testing.T) {
	ov := func(k, v string) types.BaseOptionValue { return &types.OptionValue{Key: k, Value: v} }
	if diskEnableUUIDSet(nil) {
		t.Fatal("empty config must not count as set")
	}
	if !diskEnableUUIDSet([]types.BaseOptionValue{ov("disk.enableUUID", "true")}) {
		t.Fatal("key and value compare case-insensitively")
	}
	if diskEnableUUIDSet([]types.BaseOptionValue{ov("disk.EnableUUID", "FALSE")}) {
		t.Fatal("FALSE is not set")
	}
}

func TestEnsureDiskEnableUUIDWithSimulator(t *testing.T) {
	c, _, done := newGuardSimulatorClient(t, nil)
	defer done()
	ctx := context.Background()
	vm, _ := buildVMWithVersion(t, c, "vmx-13")
	if err := c.ensureDiskEnableUUID(ctx, vm); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	var p mo.VirtualMachine
	if err := vm.Properties(ctx, vm.Reference(), []string{"config.extraConfig"}, &p); err != nil {
		t.Fatal(err)
	}
	if !diskEnableUUIDSet(p.Config.ExtraConfig) {
		t.Fatal("disk.EnableUUID=TRUE must be set after ensure")
	}
	if err := c.ensureDiskEnableUUID(ctx, vm); err != nil {
		t.Fatalf("second run must be a no-op: %v", err)
	}
}
