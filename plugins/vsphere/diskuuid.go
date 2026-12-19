package vsphere

import (
	"context"
	"fmt"
	"strings"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

// ADR-017: vSphere CSI finds a disk in the guest by its UUID, which vSphere only
// exposes when the VM has disk.EnableUUID=TRUE. The Ubuntu cloud OVA does not set
// it, so volumes failed to mount ("disk not attached to node"). Every build VM
// gets the key before it is published, so templates and every clone carry it.

const diskEnableUUIDKey = "disk.EnableUUID"

// diskEnableUUIDSet reports whether the extraConfig already enables disk UUIDs.
func diskEnableUUIDSet(extra []types.BaseOptionValue) bool {
	for _, o := range extra {
		ov := o.GetOptionValue()
		if strings.EqualFold(ov.Key, diskEnableUUIDKey) {
			return strings.EqualFold(fmt.Sprint(ov.Value), "TRUE")
		}
	}
	return false
}

// ensureDiskEnableUUID sets disk.EnableUUID=TRUE on the (powered-off) build VM
// and reads it back. It is idempotent.
func (c *govmomiClient) ensureDiskEnableUUID(ctx context.Context, vm *object.VirtualMachine) error {
	var props mo.VirtualMachine
	if err := vm.Properties(ctx, vm.Reference(), []string{"config.extraConfig"}, &props); err != nil {
		return fmt.Errorf("read build VM extraConfig: %w", err)
	}
	if props.Config != nil && diskEnableUUIDSet(props.Config.ExtraConfig) {
		return nil
	}
	task, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{
		ExtraConfig: []types.BaseOptionValue{&types.OptionValue{Key: diskEnableUUIDKey, Value: "TRUE"}},
	})
	if err == nil {
		err = task.Wait(ctx)
	}
	if err != nil {
		return fmt.Errorf("set %s=TRUE on the build VM: %w", diskEnableUUIDKey, err)
	}
	if err := vm.Properties(ctx, vm.Reference(), []string{"config.extraConfig"}, &props); err != nil {
		return fmt.Errorf("read back build VM extraConfig: %w", err)
	}
	if props.Config == nil || !diskEnableUUIDSet(props.Config.ExtraConfig) {
		return fmt.Errorf("%s=TRUE is not set on the build VM after the reconfigure", diskEnableUUIDKey)
	}
	return nil
}
