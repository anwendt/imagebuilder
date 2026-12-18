package vsphere

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"

	providererrors "github.com/anwendt/imagebuilder/pkg/provider/errors"
)

// ADR-014: the Ubuntu cloud OVA ships virtual hardware version vmx-10. vSphere
// CSI needs at least vmx-13 (officially vmx-15) to attach volumes, so every
// cloud-image build VM is upgraded right after the import, while it is powered
// off and before it is published.

// minHardwareVersion is the lowest virtual hardware version a published image
// may carry (vSphere CSI supported minimum).
const minHardwareVersion = 15

// parseHardwareVersion accepts "vmx-19" and "19" and returns 19.
func parseHardwareVersion(value string) (int, error) {
	v := strings.TrimSpace(strings.ToLower(value))
	v = strings.TrimPrefix(v, "vmx-")
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("invalid virtual hardware version %q; use the form vmx-19", value)
	}
	return n, nil
}

func formatHardwareVersion(n int) string { return "vmx-" + strconv.Itoa(n) }

// highestCommonHardwareVersion returns the highest hardware version that every
// host in required supports for VM creation. A descriptor without a host list
// applies to all hosts of the compute resource.
func highestCommonHardwareVersion(descriptors []types.VirtualMachineConfigOptionDescriptor, required []types.ManagedObjectReference) (int, error) {
	best := 0
	for _, d := range descriptors {
		if !d.CreateSupported {
			continue
		}
		n, err := parseHardwareVersion(d.Key)
		if err != nil {
			continue
		}
		if len(d.Host) > 0 {
			have := map[string]bool{}
			for _, h := range d.Host {
				have[h.Value] = true
			}
			covered := true
			for _, r := range required {
				if !have[r.Value] {
					covered = false
					break
				}
			}
			if !covered {
				continue
			}
		}
		if n > best {
			best = n
		}
	}
	if best == 0 {
		return 0, fmt.Errorf("no virtual hardware version is supported by all hosts of the target compute resource")
	}
	return best, nil
}

// targetHardwareVersion picks the version the build VM is upgraded to: the
// configured override, else the highest version all hosts of the target compute
// resource support (or the single configured host).
func (c *govmomiClient) targetHardwareVersion(ctx context.Context, vm *object.VirtualMachine, rp *object.ResourcePool, host *object.HostSystem) (int, error) {
	if c.cfg.hardwareVersion != "" {
		return parseHardwareVersion(c.cfg.hardwareVersion)
	}
	owner, err := rp.Owner(ctx)
	if err != nil {
		return 0, fmt.Errorf("resolve compute resource of the resource pool: %w", err)
	}
	cr := object.NewComputeResource(c.vc.Client, owner.Reference())
	var props mo.ComputeResource
	if err := cr.Properties(ctx, cr.Reference(), []string{"environmentBrowser", "host"}, &props); err != nil {
		return 0, fmt.Errorf("read compute resource properties: %w", err)
	}
	if props.EnvironmentBrowser == nil {
		return 0, fmt.Errorf("compute resource %s has no environment browser", cr.Reference())
	}
	required := props.Host
	if host != nil {
		required = []types.ManagedObjectReference{host.Reference()}
	}
	res, err := methods.QueryConfigOptionDescriptor(ctx, c.vc.Client, &types.QueryConfigOptionDescriptor{This: *props.EnvironmentBrowser})
	if err != nil {
		return 0, fmt.Errorf("query supported virtual hardware versions: %w", err)
	}
	return highestCommonHardwareVersion(res.Returnval, required)
}

// upgradeBuildVMHardware raises the hardware version of the powered-off build
// VM and returns the resulting version string ("vmx-19"). It fails the build
// terminally when the result would be below vmx-15.
func (c *govmomiClient) upgradeBuildVMHardware(ctx context.Context, vm *object.VirtualMachine, rp *object.ResourcePool, host *object.HostSystem) (string, error) {
	target, err := c.targetHardwareVersion(ctx, vm, rp, host)
	if err != nil {
		return "", providererrors.Terminal(fmt.Errorf("HardwareVersionUnknown: %w", err))
	}
	if target < minHardwareVersion {
		return "", providererrors.Terminal(fmt.Errorf("HardwareVersionTooLow: target virtual hardware version %s is below the required minimum %s (vSphere CSI)", formatHardwareVersion(target), formatHardwareVersion(minHardwareVersion)))
	}
	var props mo.VirtualMachine
	if err := vm.Properties(ctx, vm.Reference(), []string{"config.version"}, &props); err != nil {
		return "", fmt.Errorf("read build VM hardware version: %w", err)
	}
	current := 0
	if props.Config != nil {
		current, _ = parseHardwareVersion(props.Config.Version)
	}
	if current < target {
		task, err := vm.UpgradeVM(ctx, formatHardwareVersion(target))
		if err == nil {
			err = task.Wait(ctx)
		}
		if err != nil {
			return "", fmt.Errorf("upgrade build VM hardware from %s to %s: %w", formatHardwareVersion(current), formatHardwareVersion(target), err)
		}
		current = target
	}
	if current < minHardwareVersion {
		return "", providererrors.Terminal(fmt.Errorf("HardwareVersionTooLow: build VM has virtual hardware version %s, required minimum is %s", formatHardwareVersion(current), formatHardwareVersion(minHardwareVersion)))
	}
	return formatHardwareVersion(current), nil
}
