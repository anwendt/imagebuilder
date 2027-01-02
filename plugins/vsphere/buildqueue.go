package vsphere

import (
	"context"
	"fmt"
	"strings"

	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

// ADR-016: every build VM gets the same build address, so two builds cannot run
// at once. A build that finds another powered-on build VM in the build folder
// waits (state Pending, no import) instead of failing with
// IMAGEBUILDER_ADDRESS_IN_USE.

// activeBuildVM returns the name of a powered-on build VM of another build in
// the provider's build folder, or "" when the build address is free.
func (c *govmomiClient) activeBuildVM(ctx context.Context, finder *find.Finder, ownName string) (string, error) {
	if c.cfg.buildNet == nil {
		return "", nil
	}
	folder, err := c.findBuildFolder(ctx, finder)
	if err != nil {
		if isNotFoundErr(err) {
			return "", nil
		}
		return "", err
	}
	if folder == nil {
		return "", nil
	}
	children, err := folder.Children(ctx)
	if err != nil {
		return "", fmt.Errorf("list build folder: %w", err)
	}
	for _, child := range children {
		if child.Reference().Type != "VirtualMachine" {
			continue
		}
		var vm mo.VirtualMachine
		if err := object.NewVirtualMachine(c.vc.Client, child.Reference()).Properties(ctx, child.Reference(), []string{"name", "runtime.powerState"}, &vm); err != nil {
			if isNotFoundErr(err) {
				continue
			}
			return "", err
		}
		if vm.Name == ownName || !strings.HasPrefix(vm.Name, buildVMNamePrefix) {
			continue
		}
		if vm.Runtime.PowerState == types.VirtualMachinePowerStatePoweredOn {
			return vm.Name, nil
		}
	}
	return "", nil
}
