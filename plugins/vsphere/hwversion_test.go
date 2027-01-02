package vsphere

import (
	"context"
	"strings"
	"testing"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

func href(v string) types.ManagedObjectReference {
	return types.ManagedObjectReference{Type: "HostSystem", Value: v}
}

func desc(key string, create bool, hosts ...string) types.VirtualMachineConfigOptionDescriptor {
	d := types.VirtualMachineConfigOptionDescriptor{Key: key, CreateSupported: create}
	for _, h := range hosts {
		d.Host = append(d.Host, href(h))
	}
	return d
}

func TestParseHardwareVersion(t *testing.T) {
	for in, want := range map[string]int{"vmx-19": 19, "VMX-15": 15, " 17 ": 17} {
		got, err := parseHardwareVersion(in)
		if err != nil || got != want {
			t.Fatalf("parse %q = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "vmx-", "abc", "vmx-0", "-3"} {
		if _, err := parseHardwareVersion(in); err == nil {
			t.Fatalf("parse %q must fail", in)
		}
	}
}

func TestHighestCommonHardwareVersionUsesMinimumOfHosts(t *testing.T) {
	required := []types.ManagedObjectReference{href("h1"), href("h2")}
	descs := []types.VirtualMachineConfigOptionDescriptor{
		desc("vmx-19", true, "h1"),       // only the newer host
		desc("vmx-17", true, "h1", "h2"), // both hosts
		desc("vmx-21", false, "h1", "h2"),
		desc("vmx-15", true, "h1", "h2"),
	}
	got, err := highestCommonHardwareVersion(descs, required)
	if err != nil || got != 17 {
		t.Fatalf("got %d, %v; want 17", got, err)
	}
	if _, err := highestCommonHardwareVersion([]types.VirtualMachineConfigOptionDescriptor{desc("vmx-19", true, "h1")}, required); err == nil {
		t.Fatal("no common version must fail")
	}
	// A descriptor without a host list applies to all hosts.
	got, err = highestCommonHardwareVersion([]types.VirtualMachineConfigOptionDescriptor{desc("vmx-20", true)}, required)
	if err != nil || got != 20 {
		t.Fatalf("got %d, %v; want 20", got, err)
	}
}

func TestOperationRefKeepsHardwareVersion(t *testing.T) {
	ref := vsphereRemoteOperationRef{BuildID: "b1", VMName: "vm", HardwareVersion: "vmx-19"}
	back, err := parseVSphereRemoteOperationRef(ref.String())
	if err != nil || back.HardwareVersion != "vmx-19" {
		t.Fatalf("round trip: %+v %v", back, err)
	}
}

func buildVMWithVersion(t *testing.T, c *govmomiClient, version string) (*object.VirtualMachine, *object.ResourcePool) {
	t.Helper()
	ctx := context.Background()
	finder, err := c.vmFinder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := c.ensureBuildFolder(ctx, finder)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := finder.ResourcePool(ctx, "/DC0/host/DC0_C0/Resources")
	if err != nil {
		t.Fatal(err)
	}
	spec := types.VirtualMachineConfigSpec{
		Name:    "imagebuilder-hw-test",
		GuestId: string(types.VirtualMachineGuestOsIdentifierOtherGuest64),
		Files:   &types.VirtualMachineFileInfo{VmPathName: "[LocalDS_0]"},
		Version: version,
	}
	task, err := folder.CreateVM(ctx, spec, pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	info, err := task.WaitForResult(ctx)
	if err != nil {
		t.Skipf("simulator cannot create a %s VM: %v", version, err)
	}
	return object.NewVirtualMachine(c.vc.Client, info.Result.(types.ManagedObjectReference)), pool
}

func hardwareOf(t *testing.T, c *govmomiClient, vm *object.VirtualMachine) string {
	t.Helper()
	var p mo.VirtualMachine
	if err := vm.Properties(context.Background(), vm.Reference(), []string{"config.version"}, &p); err != nil {
		t.Fatal(err)
	}
	return p.Config.Version
}

func TestUpgradeBuildVMHardwareWithSimulator(t *testing.T) {
	c, _, done := newGuardSimulatorClient(t, nil)
	defer done()
	ctx := context.Background()
	vm, pool := buildVMWithVersion(t, c, "vmx-10")
	if got := hardwareOf(t, c, vm); got != "vmx-10" {
		t.Fatalf("precondition: version %s", got)
	}
	got, err := c.upgradeBuildVMHardware(ctx, vm, pool, nil)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if n, _ := parseHardwareVersion(got); n < minHardwareVersion {
		t.Fatalf("result %s below minimum", got)
	}
	if v := hardwareOf(t, c, vm); v != got {
		t.Fatalf("VM has %s, reported %s", v, got)
	}
	// Second run is a no-op.
	again, err := c.upgradeBuildVMHardware(ctx, vm, pool, nil)
	if err != nil || again != got {
		t.Fatalf("idempotent upgrade: %q %v", again, err)
	}
}

func TestUpgradeBuildVMHardwareOverrideBelowMinimumFails(t *testing.T) {
	c, _, done := newGuardSimulatorClient(t, nil)
	defer done()
	c.cfg.hardwareVersion = "vmx-13"
	vm, pool := buildVMWithVersion(t, c, "vmx-10")
	_, err := c.upgradeBuildVMHardware(context.Background(), vm, pool, nil)
	if err == nil || !strings.Contains(err.Error(), "HardwareVersionTooLow") {
		t.Fatalf("want HardwareVersionTooLow, got %v", err)
	}
	if v := hardwareOf(t, c, vm); v != "vmx-10" {
		t.Fatalf("VM must stay untouched, has %s", v)
	}
}
