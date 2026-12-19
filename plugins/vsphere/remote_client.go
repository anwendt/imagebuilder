package vsphere

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/guest"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/library"
	libraryfinder "github.com/vmware/govmomi/vapi/library/finder"
	"github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vapi/vcenter"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"

	"github.com/anwendt/imagebuilder/api/v1alpha1"
	"github.com/anwendt/imagebuilder/pkg/evidence"
	"github.com/anwendt/imagebuilder/pkg/plugin/platform"
	providererrors "github.com/anwendt/imagebuilder/pkg/provider/errors"
	provisionersource "github.com/anwendt/imagebuilder/pkg/provisioner/source"
)

type vsphereRemoteBuildInput struct {
	BuildID            string
	OperationRef       string
	ImageName          string
	SourceType         string
	SourceRef          string
	SourceMarketplace  *v1alpha1.MarketplaceRef
	SourceChecksum     string
	OSFamily           platform.OSFamily
	OSArch             string
	Format             platform.ImageFormat
	Tags               map[string]string
	ProviderConfigName string
	Provisioners       []v1alpha1.ProvisionerSpec
	GuestAccess        *v1alpha1.GuestAccessSpec
	// Evidence is the VMImage evidence policy; vSphere supports only
	// publisher=controller (ADR-011).
	Evidence                   *v1alpha1.EvidenceSpec
	ImageVersion               string
	EvidenceBundleAcknowledged bool
	// DeletePublishedImage deletes the published library item on cleanup when
	// it carries this build's marker (ADR-012).
	DeletePublishedImage bool
	// PublishedName renames the published library item of a finished build
	// (promotion, ADR-013).
	PublishedName string
}

type vsphereRemoteBuildState struct {
	OperationRef string
	Phase        platform.RemoteBuildPhase
	Message      string
	Done         bool
	Image        *platform.ImageRef
	Hygiene      *platform.RemoteHygieneResult
	// EvidenceBundle is returned with Done states for publisher=controller.
	EvidenceBundle *platform.RemoteEvidenceBundle
}

func (c *govmomiClient) ReconcileRemoteBuild(ctx context.Context, input vsphereRemoteBuildInput) (*vsphereRemoteBuildState, error) {
	if input.PublishedName != "" {
		// Promotion of a finished build: only the library item is touched, no
		// source, network or provisioner handling (ADR-013).
		ref, err := parseVSphereRemoteOperationRef(input.OperationRef)
		if err != nil {
			return nil, err
		}
		if ref.ImageRef == "" || ref.VerifyBoot == verifyBootPending {
			return nil, providererrors.Terminal(fmt.Errorf("PublishedNameNotApplicable: build %s has no finished published image", ref.BuildID))
		}
		return c.promoteDone(ctx, input, ref)
	}
	expandedInput, cleanup, err := c.expandVSphereRemoteProvisioners(ctx, input)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	input = expandedInput
	if input.SourceRef == "" && input.SourceMarketplace != nil {
		sourceRef, err := c.resolveMarketplaceSourceRef(ctx, input)
		if err != nil {
			return nil, err
		}
		input.SourceRef = sourceRef
	}
	if input.SourceRef == "" {
		return nil, fmt.Errorf("vsphere remote build source providerRef is required")
	}
	if err := validateVSphereRemoteProvisioners(input); err != nil {
		return nil, err
	}
	if err := c.validateVSphereRemoteNetwork(input); err != nil {
		return nil, err
	}
	if err := checkBuildFolderPath(c.cfg.buildFolder, c.cfg.protectedNames); err != nil {
		return nil, err
	}
	ref, err := parseVSphereRemoteOperationRef(input.OperationRef)
	if err != nil {
		return nil, err
	}
	if ref.ImageRef != "" {
		if ref.VerifyBoot == verifyBootPending {
			return c.verifyBootStep(ctx, input, ref)
		}
		return c.doneState(input, ref)
	}
	if ref.VMRef == "" {
		return startOnce(input.BuildID, func() (*vsphereRemoteBuildState, error) {
			return c.cloneRemoteSource(ctx, input)
		})
	}
	vm := object.NewVirtualMachine(c.vc.Client, types.ManagedObjectReference{Type: "VirtualMachine", Value: ref.VMRef})
	if err := c.requireOwnedBuildVM(ctx, vm); err != nil {
		return nil, err
	}
	if ref.ProvisionerIndex < len(input.Provisioners) {
		if err := c.ensureRemoteVMReady(ctx, vm); err != nil {
			return nil, err
		}
		if ref.ProvisionerIndex == 0 {
			if err := c.waitGuestOperations(ctx, vm, input); err != nil {
				_ = c.cleanupVSphereRemoteVM(ctx, ref)
				return nil, err
			}
		}
		if err := c.runVSphereProvisioner(ctx, vm, input, ref, input.Provisioners[ref.ProvisionerIndex]); err != nil {
			if !c.cfg.keepFailedBuild {
				_ = c.cleanupVSphereRemoteVM(ctx, ref)
			}
			return nil, err
		}
		if input.Provisioners[ref.ProvisionerIndex].Type == "evidence" {
			sha, err := c.collectAndPersistEvidence(ctx, vm, input)
			if err != nil {
				if !c.cfg.keepFailedBuild {
					_ = c.cleanupVSphereRemoteVM(ctx, ref)
				}
				return nil, providererrors.Terminal(err)
			}
			ref.EvidenceSHA256 = sha
		}
		ref.ProvisionerIndex++
		return &vsphereRemoteBuildState{
			OperationRef: ref.String(),
			Phase:        platform.RemoteBuildPhaseProvisioning,
			Message:      fmt.Sprintf("vSphere guest provisioner %d completed", ref.ProvisionerIndex-1),
		}, nil
	}
	return c.finishRemoteVM(ctx, vm, input, ref)
}

func (c *govmomiClient) resolveMarketplaceSourceRef(ctx context.Context, input vsphereRemoteBuildInput) (string, error) {
	ref := input.SourceMarketplace
	if ref == nil {
		return "", fmt.Errorf("vSphere marketplace source requires source.marketplaceRef or source.providerRef")
	}
	if strings.TrimSpace(ref.Publisher) == "" || strings.TrimSpace(ref.Offer) == "" || strings.TrimSpace(ref.SKU) == "" || strings.TrimSpace(ref.Version) == "" {
		return "", fmt.Errorf("vSphere marketplace source requires source.marketplaceRef publisher, offer, sku, and version")
	}
	candidates := vsphereMarketplaceSourceCandidates(c.cfg.extraConfig, input)
	var lastErr error
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate) == "" {
			continue
		}
		if isVSphereContentLibraryRef(candidate) {
			if _, err := c.resolveContentLibraryItem(ctx, candidate); err == nil {
				return candidate, nil
			} else {
				lastErr = err
				continue
			}
		}
		if _, err := c.resolveRemoteSourceVM(ctx, candidate); err == nil {
			return candidate, nil
		} else {
			lastErr = err
		}
	}
	if lastErr != nil {
		return "", fmt.Errorf("resolve vSphere marketplace source %s: no matching VM/template among %v: %w", vsphereMarketplaceRefKey(ref), candidates, lastErr)
	}
	return "", fmt.Errorf("resolve vSphere marketplace source %s: no source candidates configured", vsphereMarketplaceRefKey(ref))
}

func vsphereMarketplaceSourceCandidates(extra map[string]string, input vsphereRemoteBuildInput) []string {
	ref := input.SourceMarketplace
	if ref == nil {
		return nil
	}
	out := []string{}
	for _, key := range vsphereMarketplaceConfigKeys(ref) {
		if value := strings.TrimSpace(extra[key]); value != "" {
			out = append(out, value)
		}
	}
	offer := strings.TrimSpace(ref.Offer)
	sku := strings.TrimSpace(ref.SKU)
	version := strings.TrimSpace(ref.Version)
	out = append(out,
		offer+"-"+sku+"-"+version,
		offer+"-"+sku,
		offer+"-"+strings.ReplaceAll(sku, ".", "-")+"-"+version,
		offer+"-"+strings.ReplaceAll(sku, ".", "-"),
		offer+"-"+strings.ReplaceAll(sku, "_", "-"),
	)
	if strings.EqualFold(offer, "ubuntu") && strings.Contains(sku, "24.04") {
		out = append(out,
			"ubuntu-24-template",
			"ubuntu-24.04-template",
			"ubuntu-24-04-template",
			"ubuntu-24.04",
			"ubuntu-24-04",
			"ubuntu-24_04-lts",
			"ubuntu-24_04-lts-server",
		)
	}
	return compactUniqueStrings(out)
}

func vsphereMarketplaceConfigKeys(ref *v1alpha1.MarketplaceRef) []string {
	publisher := vsphereMarketplaceKeyPart(ref.Publisher)
	offer := vsphereMarketplaceKeyPart(ref.Offer)
	sku := vsphereMarketplaceKeyPart(ref.SKU)
	version := vsphereMarketplaceKeyPart(ref.Version)
	return compactUniqueStrings([]string{
		"marketplace." + publisher + "." + offer + "." + sku + "." + version,
		"marketplace." + offer + "." + sku + "." + version,
		"marketplace." + publisher + "." + offer + "." + sku,
		"marketplace." + offer + "." + sku,
	})
}

func vsphereMarketplaceRefKey(ref *v1alpha1.MarketplaceRef) string {
	return strings.Join([]string{
		vsphereMarketplaceKeyPart(ref.Publisher),
		vsphereMarketplaceKeyPart(ref.Offer),
		vsphereMarketplaceKeyPart(ref.SKU),
		vsphereMarketplaceKeyPart(ref.Version),
	}, ".")
}

func vsphereMarketplaceKeyPart(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDot := false
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDot = false
			continue
		}
		if !lastDot {
			b.WriteByte('.')
			lastDot = true
		}
	}
	return strings.Trim(b.String(), ".")
}

func compactUniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// gitSourceExpandOptions returns the outbound proxy for fetching provisioner
// sources from Git. Clusters that reach Git only through a proxy use the same
// downloadProxy as for cloud images; it never applies to vCenter traffic.
func gitSourceExpandOptions(downloadProxy string) provisionersource.ExpandOptions {
	proxy := strings.TrimSpace(downloadProxy)
	return provisionersource.ExpandOptions{HTTPProxy: proxy, HTTPSProxy: proxy}
}

func (c *govmomiClient) expandVSphereRemoteProvisioners(ctx context.Context, input vsphereRemoteBuildInput) (vsphereRemoteBuildInput, func(), error) {
	if !provisionersource.HasSources(input.Provisioners) {
		return input, func() {}, nil
	}
	workspace, err := os.MkdirTemp("", "imagebuilder-vsphere-provisioners-*")
	if err != nil {
		return input, func() {}, fmt.Errorf("create vSphere remote provisioner source workspace: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(workspace) }
	provisioners, err := provisionersource.ExpandProvisionersWithOptions(ctx, workspace, input.Provisioners, gitSourceExpandOptions(c.cfg.downloadProxy))
	if err != nil {
		cleanup()
		return input, func() {}, err
	}
	input.Provisioners = provisioners
	return input, cleanup, nil
}

func (c *govmomiClient) CleanupRemoteBuild(ctx context.Context, input vsphereRemoteBuildInput) error {
	ref, err := parseVSphereRemoteOperationRef(input.OperationRef)
	if err != nil {
		return err
	}
	if ref.BuildID == "" {
		ref.BuildID = input.BuildID
	}
	forgetStart(firstNonEmpty(ref.BuildID, input.BuildID))
	if ref.VMName == "" && input.BuildID != "" {
		ref.VMName = buildVMName(input.ImageName, input.BuildID)
	}
	var errs []error
	if err := c.cleanupVSphereRemoteVM(ctx, ref); err != nil {
		errs = append(errs, err)
	}
	if ref.BuildID != "" {
		if c.cfg.verifyBoot {
			if err := c.destroyVerifyVM(ctx, verifyVMName(input.ImageName, ref.BuildID)); err != nil {
				errs = append(errs, err)
			}
		}
		// An image whose verify boot never passed must not stay consumable;
		// a published one goes only when the core asks for it (ADR-012).
		if ref.ImageRef != "" && (ref.VerifyBoot == verifyBootPending || input.DeletePublishedImage) {
			if err := c.deleteOwnedLibraryItem(ctx, ref.ImageRef, ref.BuildID); err != nil {
				errs = append(errs, err)
			}
		}
		if err := removeEvidenceBundle(c.cfg.downloadDir, ref.BuildID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (c *govmomiClient) cloneRemoteSource(ctx context.Context, input vsphereRemoteBuildInput) (*vsphereRemoteBuildState, error) {
	if input.SourceType == "cloud-image" {
		return c.deployCloudImage(ctx, input)
	}
	if isVSphereContentLibraryRef(input.SourceRef) {
		return c.deployRemoteLibrarySource(ctx, input)
	}
	source, err := c.resolveRemoteSourceVM(ctx, input.SourceRef)
	if err != nil {
		return nil, err
	}
	dc, ds, err := c.resolveDatastore(ctx, c.cfg.datacenter, c.cfg.datastore)
	if err != nil {
		return nil, err
	}
	vmFinder := c.finder
	vmFinder.SetDatacenter(dc)
	rp, err := c.resolveResourcePool(ctx, vmFinder)
	if err != nil {
		return nil, err
	}
	host, err := c.resolveHost(ctx, vmFinder)
	if err != nil {
		return nil, err
	}
	folder, err := c.ensureBuildFolder(ctx, vmFinder)
	if err != nil {
		return nil, err
	}
	dsRef := ds.Reference()
	rpRef := rp.Reference()
	relocate := types.VirtualMachineRelocateSpec{
		Datastore: &dsRef,
		Pool:      &rpRef,
	}
	if host != nil {
		hostRef := host.Reference()
		relocate.Host = &hostRef
	}
	name := buildVMName(input.ImageName, input.BuildID)
	ref := vsphereRemoteOperationRef{BuildID: input.BuildID, VMName: name}
	task, err := source.Clone(ctx, folder, name, types.VirtualMachineCloneSpec{
		Location: relocate,
		Template: false,
		PowerOn:  false,
	})
	if err != nil {
		return nil, fmt.Errorf("clone vSphere remote source %q: %w", input.SourceRef, err)
	}
	info, err := task.WaitForResult(ctx)
	if err != nil {
		return nil, fmt.Errorf("wait for vSphere clone %q: %w", name, err)
	}
	if vmRef, ok := info.Result.(types.ManagedObjectReference); ok {
		ref.VMRef = vmRef.Value
	}
	var cloned *object.VirtualMachine
	if ref.VMRef == "" {
		cloned, err = vmFinder.VirtualMachine(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("resolve cloned vSphere VM %q: %w", name, err)
		}
		ref.VMRef = cloned.Reference().Value
	} else {
		cloned = object.NewVirtualMachine(c.vc.Client, types.ManagedObjectReference{Type: "VirtualMachine", Value: ref.VMRef})
	}
	if vsphereRemoteRequiresSSH(input) {
		if err := c.ensureVSphereRemoteNIC(ctx, vmFinder, cloned); err != nil {
			_ = c.cleanupVSphereRemoteVM(ctx, ref)
			return nil, err
		}
	}
	return &vsphereRemoteBuildState{
		OperationRef: ref.String(),
		Phase:        platform.RemoteBuildPhaseBooting,
		Message:      "vSphere remote clone created",
	}, nil
}

func (c *govmomiClient) deployRemoteLibrarySource(ctx context.Context, input vsphereRemoteBuildInput) (*vsphereRemoteBuildState, error) {
	item, err := c.resolveContentLibraryItem(ctx, input.SourceRef)
	if err != nil {
		return nil, err
	}
	dc, ds, err := c.resolveDatastore(ctx, c.cfg.datacenter, c.cfg.datastore)
	if err != nil {
		return nil, err
	}
	vmFinder := c.finder
	vmFinder.SetDatacenter(dc)
	rp, err := c.resolveResourcePool(ctx, vmFinder)
	if err != nil {
		return nil, err
	}
	host, err := c.resolveHost(ctx, vmFinder)
	if err != nil {
		return nil, err
	}
	folder, err := c.ensureBuildFolder(ctx, vmFinder)
	if err != nil {
		return nil, err
	}
	restClient, err := c.restClient(ctx)
	if err != nil {
		return nil, err
	}
	manager := vcenter.NewManager(restClient)
	name := buildVMName(input.ImageName, input.BuildID)
	ref := vsphereRemoteOperationRef{BuildID: input.BuildID, VMName: name}
	moref, err := c.deployContentLibraryItem(ctx, manager, item, name, ds.Reference().Value, rp.Reference().Value, hostReferenceValue(host), folder.Reference().Value)
	if err != nil {
		_ = c.cleanupVSphereRemoteVM(ctx, ref)
		return nil, err
	}
	ref.VMRef = moref.Value
	vm := object.NewVirtualMachine(c.vc.Client, *moref)
	if vsphereRemoteRequiresSSH(input) {
		if err := c.ensureVSphereRemoteNIC(ctx, vmFinder, vm); err != nil {
			_ = c.cleanupVSphereRemoteVM(ctx, ref)
			return nil, err
		}
	}
	return &vsphereRemoteBuildState{
		OperationRef: ref.String(),
		Phase:        platform.RemoteBuildPhaseBooting,
		Message:      "vSphere content library source deployed",
	}, nil
}

func (c *govmomiClient) deployContentLibraryItem(ctx context.Context, manager *vcenter.Manager, item *library.Item, name, datastoreID, resourcePoolID, hostID, folderID string) (*types.ManagedObjectReference, error) {
	switch item.Type {
	case library.ItemTypeOVF:
		deploy := vcenter.Deploy{
			DeploymentSpec: vcenter.DeploymentSpec{
				Name:                name,
				Annotation:          c.cfg.annotation,
				DefaultDatastoreID:  datastoreID,
				AcceptAllEULA:       true,
				StorageProvisioning: c.cfg.diskProvisioning,
			},
			Target: vcenter.Target{
				ResourcePoolID: resourcePoolID,
				HostID:         hostID,
				FolderID:       folderID,
			},
		}
		if c.cfg.deployment != "" {
			deploy.AdditionalParams = append(deploy.AdditionalParams, vcenter.AdditionalParams{
				Class:       vcenter.ClassDeploymentOptionParams,
				Type:        vcenter.TypeDeploymentOptionParams,
				SelectedKey: c.cfg.deployment,
			})
		}
		return manager.DeployLibraryItem(ctx, item.ID, deploy)
	case library.ItemTypeVMTX:
		storage := &vcenter.DiskStorage{
			Datastore: datastoreID,
			StoragePolicy: &vcenter.StoragePolicy{
				Type: "USE_SOURCE_POLICY",
			},
		}
		return manager.DeployTemplateLibraryItem(ctx, item.ID, vcenter.DeployTemplate{
			Name:          name,
			Description:   c.cfg.annotation,
			DiskStorage:   storage,
			VMHomeStorage: storage,
			Placement: &vcenter.Placement{
				ResourcePool: resourcePoolID,
				Host:         hostID,
				Folder:       folderID,
			},
			PoweredOn: false,
		})
	default:
		return nil, fmt.Errorf("vSphere content library item %q has unsupported type %q; use OVF or VM Template items", item.Name, item.Type)
	}
}

func (c *govmomiClient) resolveContentLibraryItem(ctx context.Context, ref string) (*library.Item, error) {
	restClient, err := c.restClient(ctx)
	if err != nil {
		return nil, err
	}
	manager := library.NewManager(restClient)
	if id, ok := contentLibraryItemID(ref); ok {
		item, err := manager.GetLibraryItem(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("find content library item %q: %w", id, err)
		}
		return item, nil
	}
	path, ok := contentLibraryPath(ref)
	if !ok {
		return nil, fmt.Errorf("invalid vSphere content library source reference %q", ref)
	}
	results, err := libraryfinder.NewFinder(manager).Find(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("find content library source %q: %w", path, err)
	}
	items := make([]*library.Item, 0, len(results))
	for _, result := range results {
		if item, ok := result.GetResult().(library.Item); ok {
			itemCopy := item
			items = append(items, &itemCopy)
		}
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("content library source %q did not match any library item", path)
	}
	if len(items) > 1 {
		return nil, fmt.Errorf("content library source %q matched %d items; use a unique path or library-item:<id>", path, len(items))
	}
	return items[0], nil
}

func (c *govmomiClient) restClient(ctx context.Context) (*rest.Client, error) {
	restClient := rest.NewClient(c.vc.Client)
	if err := restClient.Login(ctx, url.UserPassword(c.cfg.username, c.cfg.password)); err != nil {
		return nil, fmt.Errorf("login to vSphere REST API: %w", err)
	}
	return restClient, nil
}

func isVSphereContentLibraryRef(ref string) bool {
	_, itemID := contentLibraryItemID(ref)
	_, itemPath := contentLibraryPath(ref)
	return itemID || itemPath
}

func contentLibraryItemID(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	for _, prefix := range []string{"library-item:", "content-library-item:"} {
		if strings.HasPrefix(ref, prefix) {
			id := strings.TrimSpace(strings.TrimPrefix(ref, prefix))
			return id, id != ""
		}
	}
	return "", false
}

func contentLibraryPath(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	for _, prefix := range []string{"content-library:", "library:"} {
		if strings.HasPrefix(ref, prefix) {
			path := strings.TrimSpace(strings.TrimPrefix(ref, prefix))
			if path != "" && !strings.HasPrefix(path, "/") {
				path = "/" + path
			}
			return path, path != ""
		}
	}
	return "", false
}

func hostReferenceValue(host *object.HostSystem) string {
	if host == nil {
		return ""
	}
	return host.Reference().Value
}

func (c *govmomiClient) resolveRemoteSourceVM(ctx context.Context, ref string) (*object.VirtualMachine, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, fmt.Errorf("vSphere source providerRef is required")
	}
	if strings.HasPrefix(ref, "vm-") {
		return object.NewVirtualMachine(c.vc.Client, types.ManagedObjectReference{Type: "VirtualMachine", Value: ref}), nil
	}
	dc, err := c.finder.Datacenter(ctx, c.cfg.datacenter)
	if err != nil {
		return nil, fmt.Errorf("find datacenter %q: %w", c.cfg.datacenter, err)
	}
	finder := c.finder
	finder.SetDatacenter(dc)
	vm, err := finder.VirtualMachine(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("find vSphere source VM/template %q: %w", ref, err)
	}
	return vm, nil
}

func (c *govmomiClient) ensureRemoteVMReady(ctx context.Context, vm *object.VirtualMachine) error {
	powered, err := vmPowerState(ctx, vm)
	if err != nil {
		return err
	}
	if powered != types.VirtualMachinePowerStatePoweredOn {
		task, err := vm.PowerOn(ctx)
		if err != nil {
			return fmt.Errorf("power on vSphere remote VM: %w", err)
		}
		if err := task.Wait(ctx); err != nil {
			return fmt.Errorf("wait for vSphere remote VM power on: %w", err)
		}
	}
	deadline := time.Now().Add(10 * time.Minute)
	for {
		ready, err := vm.IsToolsRunning(ctx)
		if err != nil {
			return fmt.Errorf("check VMware Tools status: %w", err)
		}
		if ready {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for VMware Tools")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
}

func (c *govmomiClient) validateVSphereRemoteNetwork(input vsphereRemoteBuildInput) error {
	if vsphereRemoteRequiresSSH(input) && strings.TrimSpace(c.cfg.network) == "" {
		return fmt.Errorf("vSphere remote build with SSH guest access requires ProviderConfig extra network")
	}
	return nil
}

func (c *govmomiClient) ensureVSphereRemoteNIC(ctx context.Context, finder *find.Finder, vm *object.VirtualMachine) error {
	network, err := finder.Network(ctx, c.cfg.network)
	if err != nil {
		return fmt.Errorf("find vSphere remote network %q: %w", c.cfg.network, err)
	}
	backing, err := network.EthernetCardBackingInfo(ctx)
	if err != nil {
		return fmt.Errorf("resolve vSphere remote network backing %q: %w", c.cfg.network, err)
	}
	devices, err := vm.Device(ctx)
	if err != nil {
		return fmt.Errorf("read vSphere remote VM devices: %w", err)
	}
	nics := devices.SelectByType((*types.VirtualEthernetCard)(nil))
	if len(nics) == 0 {
		nic := &types.VirtualVmxnet3{
			VirtualVmxnet: types.VirtualVmxnet{
				VirtualEthernetCard: types.VirtualEthernetCard{
					VirtualDevice: types.VirtualDevice{
						Key:     -100,
						Backing: backing,
						Connectable: &types.VirtualDeviceConnectInfo{
							StartConnected:    true,
							Connected:         true,
							AllowGuestControl: true,
						},
					},
					AddressType: string(types.VirtualEthernetCardMacTypeGenerated),
				},
			},
		}
		specs, err := object.VirtualDeviceList{nic}.ConfigSpec(types.VirtualDeviceConfigSpecOperationAdd)
		if err != nil {
			return fmt.Errorf("create vSphere remote NIC config: %w", err)
		}
		task, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{DeviceChange: specs})
		if err != nil {
			return fmt.Errorf("add vSphere remote NIC: %w", err)
		}
		if err := task.Wait(ctx); err != nil {
			return fmt.Errorf("wait for vSphere remote NIC add: %w", err)
		}
		return nil
	}
	for _, device := range nics {
		card := device.(types.BaseVirtualEthernetCard).GetVirtualEthernetCard()
		card.Backing = backing
		if card.Connectable == nil {
			card.Connectable = &types.VirtualDeviceConnectInfo{}
		}
		card.Connectable.StartConnected = true
		card.Connectable.Connected = true
	}
	specs, err := nics.ConfigSpec(types.VirtualDeviceConfigSpecOperationEdit)
	if err != nil {
		return fmt.Errorf("create vSphere remote NIC edit config: %w", err)
	}
	task, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{DeviceChange: specs})
	if err != nil {
		return fmt.Errorf("configure vSphere remote NIC: %w", err)
	}
	if err := task.Wait(ctx); err != nil {
		return fmt.Errorf("wait for vSphere remote NIC configure: %w", err)
	}
	return nil
}

func (c *govmomiClient) runVSphereProvisioner(ctx context.Context, vm *object.VirtualMachine, input vsphereRemoteBuildInput, ref vsphereRemoteOperationRef, spec v1alpha1.ProvisionerSpec) error {
	program, args, err := vsphereGuestProgram(input, spec)
	if err != nil {
		return err
	}
	auth, err := c.remoteGuestAuthFor(input)
	if err != nil {
		return err
	}
	ops := guest.NewOperationsManager(c.vc.Client, vm.Reference())
	pm, err := ops.ProcessManager(ctx)
	if err != nil {
		return fmt.Errorf("create vSphere guest process manager: %w", err)
	}
	progSpec := &types.GuestProgramSpec{
		ProgramPath: program,
		Arguments:   args,
	}
	guestEnv, err := vsphereGuestEnv(input, spec)
	if err != nil {
		return err
	}
	progSpec.EnvVariables = guestEnv
	// A package upgrade can restart VMware Tools, which ends the running guest
	// process without an exit code. Such a provisioner is started again after
	// the tools are back; provisioners must therefore be safe to re-run.
	var runErr error
	for attempt := 1; attempt <= guestRunAttempts; attempt++ {
		runErr = c.startAndWaitGuest(ctx, pm, auth, progSpec, ref.ProvisionerIndex)
		if runErr == nil || !guestRetryable(runErr) || attempt == guestRunAttempts {
			break
		}
		slog.Default().Warn("vsphere guest provisioner interrupted, starting it again",
			slog.Int("provisioner", ref.ProvisionerIndex), slog.Int("attempt", attempt), slog.String("error", runErr.Error()))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(guestRetryDelay):
		}
		if err := c.ensureRemoteVMReady(ctx, vm); err != nil {
			return err
		}
	}
	if runErr != nil {
		if input.OSFamily == platform.OSFamilyLinux {
			if tail := c.guestLogTail(ctx, vm, auth); tail != "" {
				return fmt.Errorf("%w; provisioning log tail:\n%s", runErr, tail)
			}
		}
		return runErr
	}
	return nil
}

func guestProvisionerLabel(index int) string {
	if index < 0 {
		return "vSphere guest command"
	}
	return fmt.Sprintf("vSphere guest provisioner %d", index)
}

func waitGuestProcess(ctx context.Context, pm *guest.ProcessManager, auth types.BaseGuestAuthentication, pid int64, index int) error {
	for {
		procs, err := pm.ListProcesses(ctx, auth, []int64{pid})
		if err != nil {
			return fmt.Errorf("list %s process: %w", guestProvisionerLabel(index), err)
		}
		if len(procs) == 0 {
			return fmt.Errorf("%s process %d disappeared", guestProvisionerLabel(index), pid)
		}
		if procs[0].EndTime != nil {
			if procs[0].ExitCode != 0 {
				return fmt.Errorf("%s: %w", guestProvisionerLabel(index), &guestExitError{code: procs[0].ExitCode})
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

func (c *govmomiClient) finishRemoteVM(ctx context.Context, vm *object.VirtualMachine, input vsphereRemoteBuildInput, ref vsphereRemoteOperationRef) (*vsphereRemoteBuildState, error) {
	if evidence.IsController(input.Evidence) && ref.EvidenceSHA256 == "" {
		_ = c.cleanupVSphereRemoteVM(ctx, ref)
		return nil, providererrors.Terminal(fmt.Errorf("EvidenceBundleMissing: build %s reached publication without retrieving the guest evidence outbox; spec.evidence.publisher controller needs an evidence provisioner", input.BuildID))
	}
	credentialRevoked := false
	if state, err := vmPowerState(ctx, vm); err == nil && state == types.VirtualMachinePowerStatePoweredOn {
		if c.cfg.revokeBuildCredential && c.usesDerivedGuestCredential(input) {
			revoked, err := c.revokeBuildLogin(ctx, vm, input)
			if err != nil {
				_ = c.cleanupVSphereRemoteVM(ctx, ref)
				return nil, err
			}
			credentialRevoked = revoked
		}
		if err := vm.ShutdownGuest(ctx); err != nil {
			_ = c.cleanupVSphereRemoteVM(ctx, ref)
			return nil, fmt.Errorf("shutdown vSphere remote VM guest: %w", err)
		}
		if err := vm.WaitForPowerState(ctx, types.VirtualMachinePowerStatePoweredOff); err != nil {
			_ = c.cleanupVSphereRemoteVM(ctx, ref)
			return nil, fmt.Errorf("wait for vSphere remote VM shutdown: %w", err)
		}
	}
	if err := c.ensureDiskEnableUUID(ctx, vm); err != nil {
		_ = c.cleanupVSphereRemoteVM(ctx, ref)
		return nil, err
	}
	templateVerified := false
	if input.SourceType == "cloud-image" {
		if err := c.scrubBuildConfig(ctx, vm); err != nil {
			_ = c.cleanupVSphereRemoteVM(ctx, ref)
			return nil, err
		}
	}
	if c.cfg.publishToLibrary {
		itemID, err := c.publishVMTemplate(ctx, vm, input)
		if err != nil {
			_ = c.cleanupVSphereRemoteVM(ctx, ref)
			return nil, err
		}
		if input.SourceType == "cloud-image" {
			if err := c.verifyPublishedTemplate(ctx, input.ImageName); err != nil {
				_ = c.cleanupVSphereRemoteVM(ctx, ref)
				return nil, err
			}
			templateVerified = true
		}
		if err := c.destroyOwnedBuildVM(ctx, vm); err != nil {
			return nil, fmt.Errorf("remove build VM after publishing %q: %w", itemID, err)
		}
		ref.ImageRef = itemID
		ref.CredentialRevoked = credentialRevoked
		ref.TemplateVerified = templateVerified
		if c.cfg.verifyBoot {
			ref.VerifyBoot = verifyBootPending
			return &vsphereRemoteBuildState{
				OperationRef: ref.String(),
				Phase:        platform.RemoteBuildPhaseRegistering,
				Message:      "vSphere template published to the content library; verify boot pending",
			}, nil
		}
		return c.doneState(input, ref)
	}
	if c.cfg.markAsTemplate {
		if err := vm.MarkAsTemplate(ctx); err != nil {
			_ = c.cleanupVSphereRemoteVM(ctx, ref)
			return nil, fmt.Errorf("mark vSphere remote VM as template: %w", err)
		}
	}
	ref.ImageRef = firstNonEmpty(ref.VMRef, vm.Reference().Value)
	return c.doneState(input, ref)
}

// doneState is the Done response for a registered image. It is also returned
// for every later reconcile of the same build.
func (c *govmomiClient) doneState(input vsphereRemoteBuildInput, ref vsphereRemoteOperationRef) (*vsphereRemoteBuildState, error) {
	bundle, err := doneEvidenceBundle(c.cfg.downloadDir, input, ref)
	if err != nil {
		return nil, err
	}
	state := &vsphereRemoteBuildState{
		OperationRef:   ref.String(),
		Phase:          platform.RemoteBuildPhaseReady,
		Done:           true,
		EvidenceBundle: bundle,
	}
	if c.cfg.publishToLibrary {
		state.Message = "vSphere remote image published to the content library"
		state.Image = vsphereRemoteImage(input, firstNonEmpty(c.cfg.contentLibrary, c.cfg.contentLibraryID), ref.ImageRef)
		state.Image.Tags["imagebuilder.io/registration-mode"] = "content-library-template"
		state.Hygiene = vsphereRemoteHygieneLibrary(input, ref.ImageRef, ref.CredentialRevoked, ref.TemplateVerified)
	} else {
		state.Message = "vSphere remote image registered from cloned VM"
		state.Image = vsphereRemoteImage(input, c.cfg.datacenter, ref.ImageRef)
		state.Hygiene = vsphereRemoteHygiene(input, ref.ImageRef)
	}
	if ref.VerifyBoot == verifyBootPassed {
		state.Hygiene.Checks = append(state.Hygiene.Checks, verifyBootCheck)
	}
	if ref.EvidenceSHA256 != "" {
		state.Hygiene.Checks = append(state.Hygiene.Checks, "vsphere-evidence-outbox-retrieved")
	}
	if ref.HardwareVersion != "" {
		state.Message += " (hardware version " + ref.HardwareVersion + ")"
		state.Hygiene.Checks = append(state.Hygiene.Checks, "vsphere-hardware-version-"+ref.HardwareVersion)
		if state.Image != nil {
			state.Image.Tags["imagebuilder.io/hardware-version"] = ref.HardwareVersion
		}
	}
	return state, nil
}

func (c *govmomiClient) cleanupVSphereRemoteVM(ctx context.Context, ref vsphereRemoteOperationRef) error {
	if ref.VMRef == "" && ref.VMName == "" {
		return nil
	}
	if err := checkBuildFolderPath(c.cfg.buildFolder, c.cfg.protectedNames); err != nil {
		return err
	}
	vm := object.NewVirtualMachine(c.vc.Client, types.ManagedObjectReference{Type: "VirtualMachine", Value: ref.VMRef})
	if ref.VMRef == "" {
		if err := checkBuildVMName(ref.VMName, c.cfg.protectedNames); err != nil {
			return err
		}
		finder, err := c.vmFinder(ctx)
		if err != nil {
			return err
		}
		resolved, err := finder.VirtualMachine(ctx, strings.TrimRight(c.cfg.buildFolder, "/")+"/"+ref.VMName)
		if err != nil {
			return nil
		}
		vm = resolved
	}
	return c.destroyOwnedBuildVM(ctx, vm)
}

func vmPowerState(ctx context.Context, vm *object.VirtualMachine) (types.VirtualMachinePowerState, error) {
	var obj mo.VirtualMachine
	if err := vm.Properties(ctx, vm.Reference(), []string{"runtime.powerState"}, &obj); err != nil {
		return "", fmt.Errorf("read vSphere VM power state: %w", err)
	}
	return obj.Runtime.PowerState, nil
}

func validateVSphereRemoteProvisioners(input vsphereRemoteBuildInput) error {
	for _, provisioner := range input.Provisioners {
		switch provisioner.Type {
		case "shell":
			if input.OSFamily == platform.OSFamilyWindows {
				return fmt.Errorf("shell provisioner is not supported for vSphere Windows remote builds; use powershell or file")
			}
		case "powershell":
			if input.OSFamily == platform.OSFamilyLinux {
				return fmt.Errorf("powershell provisioner is not supported for vSphere Linux remote builds; use shell or file")
			}
		case "file":
		case "evidence":
			if !evidence.IsController(input.Evidence) {
				return fmt.Errorf("vSphere supports the evidence provisioner only with spec.evidence.publisher controller (ADR-011)")
			}
			if input.OSFamily != platform.OSFamilyLinux {
				return fmt.Errorf("evidence provisioner is not supported for vSphere %s remote builds; only linux guests are supported", input.OSFamily)
			}
		default:
			return fmt.Errorf("provisioner type %q is not supported by vSphere remote build", provisioner.Type)
		}
	}
	return nil
}

func vsphereRemoteRequiresSSH(input vsphereRemoteBuildInput) bool {
	return input.GuestAccess != nil && strings.EqualFold(strings.TrimSpace(input.GuestAccess.Protocol), "ssh")
}

func vsphereGuestProgram(input vsphereRemoteBuildInput, spec v1alpha1.ProvisionerSpec) (string, string, error) {
	switch spec.Type {
	case "shell":
		if input.OSFamily != platform.OSFamilyLinux {
			return "", "", fmt.Errorf("shell provisioner requires linux OS family for vSphere remote build")
		}
		if strings.TrimSpace(spec.Inline) == "" {
			return "", "", fmt.Errorf("shell provisioner requires inline content for vSphere remote build")
		}
		return "/bin/sh", "-c " + shellQuote("exec >>"+guestProvisionLog+" 2>&1\n"+spec.Inline), nil
	case "powershell":
		if input.OSFamily != platform.OSFamilyWindows {
			return "", "", fmt.Errorf("powershell provisioner requires windows OS family for vSphere remote build")
		}
		if strings.TrimSpace(spec.Inline) == "" {
			return "", "", fmt.Errorf("powershell provisioner requires inline content for vSphere remote build")
		}
		return "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe", "-NoProfile -ExecutionPolicy Bypass -Command " + powershellQuote(spec.Inline), nil
	case "evidence":
		if !evidence.IsController(input.Evidence) {
			return "", "", fmt.Errorf("vSphere supports the evidence provisioner only with spec.evidence.publisher controller (ADR-011)")
		}
		if input.OSFamily != platform.OSFamilyLinux {
			return "", "", fmt.Errorf("evidence provisioner requires linux OS family for vSphere remote build")
		}
		if strings.TrimSpace(spec.Inline) == "" {
			return "", "", fmt.Errorf("evidence provisioner requires inline content after source expansion")
		}
		exports := evidence.GuestEnvExports(evidence.GuestInput{
			BuildID:   input.BuildID,
			ImageName: input.ImageName,
			SourceRef: input.SourceRef,
			Policy:    input.Evidence,
		})
		return "/bin/sh", "-c " + shellQuote("exec >>"+guestProvisionLog+" 2>&1\n"+exports+"\n"+spec.Inline), nil
	case "file":
		if strings.TrimSpace(spec.Inline) == "" {
			return "", "", fmt.Errorf("file provisioner requires inline content for vSphere remote build")
		}
		if len(spec.Args) != 1 || strings.TrimSpace(spec.Args[0]) == "" {
			return "", "", fmt.Errorf("file provisioner requires destination path in args[0] for vSphere remote build")
		}
		return vsphereFileProvisionerProgram(input, spec.Inline, spec.Args[0])
	default:
		return "", "", fmt.Errorf("provisioner type %q is not supported by vSphere remote build", spec.Type)
	}
}

func vsphereFileProvisionerProgram(input vsphereRemoteBuildInput, content, destination string) (string, string, error) {
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	switch input.OSFamily {
	case platform.OSFamilyLinux:
		dir := path.Dir(destination)
		script := strings.Join([]string{
			"set -eu",
			"install -d -m 0755 " + shellQuote(dir),
			"base64 -d > " + shellQuote(destination) + " <<'__IMAGEBUILDER_FILE__'",
			encoded,
			"__IMAGEBUILDER_FILE__",
			"chmod 0600 " + shellQuote(destination),
		}, "\n")
		return "/bin/sh", "-c " + shellQuote(script), nil
	case platform.OSFamilyWindows:
		script := strings.Join([]string{
			"$destination = " + powershellQuote(destination),
			"$parent = Split-Path -Parent $destination",
			"if ($parent) { New-Item -ItemType Directory -Force -Path $parent | Out-Null }",
			"$bytes = [Convert]::FromBase64String(" + powershellQuote(encoded) + ")",
			"[IO.File]::WriteAllBytes($destination, $bytes)",
		}, "\n")
		return "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe", "-NoProfile -ExecutionPolicy Bypass -Command " + powershellQuote(script), nil
	default:
		return "", "", fmt.Errorf("file provisioner requires linux or windows OS family for vSphere remote build")
	}
}

type vsphereRemoteOperationRef struct {
	BuildID          string
	VMName           string
	VMRef            string
	ImageRef         string
	ProvisionerIndex int
	// EvidenceSHA256 is the digest of the retrieved guest evidence bundle.
	EvidenceSHA256 string
	// VerifyBoot is "", "pending" or "passed".
	VerifyBoot        string
	CredentialRevoked bool
	TemplateVerified  bool
	// HardwareVersion is the virtual hardware version of the build VM (ADR-014).
	HardwareVersion string
}

func (r vsphereRemoteOperationRef) String() string {
	values := url.Values{}
	if r.VMName != "" {
		values.Set("vmName", r.VMName)
	}
	if r.VMRef != "" {
		values.Set("vmRef", r.VMRef)
	}
	if r.ImageRef != "" {
		values.Set("imageRef", r.ImageRef)
	}
	if r.ProvisionerIndex > 0 {
		values.Set("provisionerIndex", strconv.Itoa(r.ProvisionerIndex))
	}
	if r.EvidenceSHA256 != "" {
		values.Set("evidenceSha256", r.EvidenceSHA256)
	}
	if r.VerifyBoot != "" {
		values.Set("verifyBoot", r.VerifyBoot)
	}
	if r.CredentialRevoked {
		values.Set("credentialRevoked", "true")
	}
	if r.TemplateVerified {
		values.Set("templateVerified", "true")
	}
	if r.HardwareVersion != "" {
		values.Set("hardwareVersion", r.HardwareVersion)
	}
	u := url.URL{Scheme: "vsphere", Host: "remote-build", Path: "/" + r.BuildID, RawQuery: values.Encode()}
	return u.String()
}

func parseVSphereRemoteOperationRef(value string) (vsphereRemoteOperationRef, error) {
	if value == "" {
		return vsphereRemoteOperationRef{}, nil
	}
	u, err := url.Parse(value)
	if err != nil {
		return vsphereRemoteOperationRef{}, fmt.Errorf("parse vSphere remote operation ref: %w", err)
	}
	if u.Scheme != "vsphere" || u.Host != "remote-build" {
		return vsphereRemoteOperationRef{}, fmt.Errorf("invalid vSphere remote operation ref %q", value)
	}
	index := 0
	if rawIndex := u.Query().Get("provisionerIndex"); rawIndex != "" {
		parsed, err := strconv.Atoi(rawIndex)
		if err != nil || parsed < 0 {
			return vsphereRemoteOperationRef{}, fmt.Errorf("invalid vSphere remote operation ref provisionerIndex %q", rawIndex)
		}
		index = parsed
	}
	return vsphereRemoteOperationRef{
		BuildID:          strings.TrimPrefix(u.Path, "/"),
		VMName:           u.Query().Get("vmName"),
		VMRef:            u.Query().Get("vmRef"),
		ImageRef:         u.Query().Get("imageRef"),
		ProvisionerIndex: index,
		EvidenceSHA256:   u.Query().Get("evidenceSha256"),
		VerifyBoot:       u.Query().Get("verifyBoot"),

		CredentialRevoked: u.Query().Get("credentialRevoked") == "true",
		TemplateVerified:  u.Query().Get("templateVerified") == "true",
		HardwareVersion:   u.Query().Get("hardwareVersion"),
	}, nil
}

func vsphereRemoteHygieneLibrary(input vsphereRemoteBuildInput, resultRef string, credentialRevoked, templateVerified bool) *platform.RemoteHygieneResult {
	h := vsphereRemoteHygiene(input, resultRef)
	if credentialRevoked {
		h.Checks = append(h.Checks, revokeCheckName)
	}
	if templateVerified {
		h.Checks = append(h.Checks, templateConfigCleanCheck)
	}
	h.Checks = append(h.Checks, "vsphere-content-library-template-published", "vsphere-build-vm-destroyed")
	return h
}

func vsphereRemoteImage(input vsphereRemoteBuildInput, location, id string) *platform.ImageRef {
	tags := cloneStringMap(input.Tags)
	tags["imagebuilder.io/provider"] = "vsphere"
	tags["imagebuilder.io/registration-mode"] = "remote-clone"
	tags["imagebuilder.io/format"] = string(input.Format)
	return &platform.ImageRef{
		ID:       id,
		Name:     input.ImageName,
		Location: location,
		Tags:     tags,
	}
}

func vsphereRemoteHygiene(input vsphereRemoteBuildInput, resultRef string) *platform.RemoteHygieneResult {
	checks := []string{"vsphere-clone-completed"}
	if len(input.Provisioners) > 0 {
		checks = append(checks, "vsphere-guest-operations-provisioners-completed", "vsphere-guest-shutdown-completed")
	}
	return &platform.RemoteHygieneResult{
		Status:    "passed",
		Message:   "vSphere remote build completed",
		Checks:    checks,
		ResultRef: resultRef,
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func powershellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

const (
	guestRunAttempts = 4
	guestRetryDelay  = 20 * time.Second
)

func (c *govmomiClient) startAndWaitGuest(ctx context.Context, pm *guest.ProcessManager, auth types.BaseGuestAuthentication, spec *types.GuestProgramSpec, index int) error {
	pid, err := pm.StartProgram(ctx, auth, spec)
	if err != nil {
		return fmt.Errorf("start %s: %w", guestProvisionerLabel(index), err)
	}
	return waitGuestProcess(ctx, pm, auth, pid, index)
}

// guestRetryable reports whether a guest run ended without a verdict of the
// script itself (process vanished, tools unavailable) and may be started again.
func guestRetryable(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var exitErr *guestExitError
	return !errors.As(err, &exitErr)
}

var guestEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// vsphereGuestEnv builds the environment of a guest provisioner process: the
// Linux defaults first, then the provisioner's literal env, which overrides a
// default of the same name.
func vsphereGuestEnv(input vsphereRemoteBuildInput, spec v1alpha1.ProvisionerSpec) ([]string, error) {
	values := map[string]string{}
	var order []string
	set := func(name, value string) {
		if _, ok := values[name]; !ok {
			order = append(order, name)
		}
		values[name] = value
	}
	if input.OSFamily == platform.OSFamilyLinux {
		set("HOME", "/root")
		set("PATH", "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin")
		set("DEBIAN_FRONTEND", "noninteractive")
		set("LANG", "C.UTF-8")
	}
	for _, e := range spec.Env {
		if e.ValueFrom != nil {
			return nil, fmt.Errorf("provisioner env %q: valueFrom is not supported for vSphere remote builds", e.Name)
		}
		if !guestEnvName.MatchString(e.Name) {
			return nil, fmt.Errorf("provisioner env name %q is invalid", e.Name)
		}
		set(e.Name, e.Value)
	}
	out := make([]string, 0, len(order))
	for _, name := range order {
		out = append(out, name+"="+values[name])
	}
	return out, nil
}
