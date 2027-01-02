// api/v1alpha1/vmimage_webhook.go
//
// Validating Admission Webhook for VMImage (AS-026, AS-047, REQ-008).
//
// Enforces rules that cannot be expressed as kubebuilder markers alone:
//   - downloadable spec.source.url values must not resolve to a private / cloud-metadata IP (SSRF, AS-047)
//   - spec.source.checksum is required when downloadable spec.source.url is set (AS-010)
//   - spec.targets must not be empty
//
// Registration in cmd/operator/main.go (or manager setup):
//   if err := (&v1alpha1.VMImage{}).SetupWebhookWithManager(mgr); err != nil { ... }
//
// +kubebuilder:webhook:path=/validate-imagebuilder-io-v1alpha1-vmimage,mutating=false,failurePolicy=fail,matchPolicy=Equivalent,sideEffects=None,groups=imagebuilder.io,resources=vmimages,verbs=create;update,versions=v1alpha1,name=vvmimage.kb.io,admissionReviewVersions=v1,timeoutSeconds=10,serviceName=imagebuilder-webhook-service,serviceNamespace=imagebuilder-system

package v1alpha1

import (
	"context"

	"fmt"
	"path"
	"reflect"
	"regexp"
	"strings"

	"github.com/anwendt/imagebuilder/pkg/security/guestidentity"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// SetupWebhookWithManager registers the VMImage validating webhook.
func (r *VMImage) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr, r).WithValidator(vmImageValidator{}).Complete()
}

var _ admission.Validator[*VMImage] = vmImageValidator{}

type vmImageValidator struct{}

func (vmImageValidator) ValidateCreate(_ context.Context, obj *VMImage) (admission.Warnings, error) {
	return obj.validate()
}

func (vmImageValidator) ValidateUpdate(_ context.Context, oldObj *VMImage, newObj *VMImage) (admission.Warnings, error) {
	return newObj.validateUpdate(oldObj)
}

func (vmImageValidator) ValidateDelete(_ context.Context, _ *VMImage) (admission.Warnings, error) {
	return nil, nil
}

// ValidateCreate validates a new VMImage.
func (r *VMImage) ValidateCreate() (admission.Warnings, error) {
	return r.validate()
}

// ValidateUpdate validates a VMImage update.
func (r *VMImage) ValidateUpdate(old runtime.Object) (admission.Warnings, error) {
	oldImage, _ := old.(*VMImage)
	return r.validateUpdate(oldImage)
}

// ValidateDelete is a no-op — VMImage deletions are always allowed.
func (r *VMImage) ValidateDelete() (admission.Warnings, error) {
	return nil, nil
}

// validate runs all admission checks for VMImage.
func (r *VMImage) validate() (admission.Warnings, error) {
	var errs []error

	// AS-010: checksum required whenever a downloadable source URL is provided.
	if strings.HasPrefix(r.Spec.Source.URL, "https://") && r.Spec.Source.Checksum == "" {
		errs = append(errs, fmt.Errorf(
			"spec.source.checksum is required when spec.source.url is set (AS-010)"))
	}
	buildMode := r.Spec.Build.Mode
	if buildMode == "" {
		buildMode = BuildModeLocal
	}
	if err := validateOSSpec(r.Spec.OS); err != nil {
		errs = append(errs, err)
	}
	if err := validateArtifactDeletionPolicy(r.ArtifactDeletionPolicy()); err != nil {
		errs = append(errs, err)
	}
	if err := validatePromotedName(r.PromotedName()); err != nil {
		errs = append(errs, err)
	}
	switch buildMode {
	case BuildModeLocal, BuildModeRemote:
	default:
		errs = append(errs, fmt.Errorf("spec.build.mode must be local or remote"))
	}
	if buildMode == BuildModeLocal && effectiveArtifactStorageType(r.Spec.Build) != "pvc" {
		errs = append(errs, fmt.Errorf("spec.build.artifactStorage.type must be pvc for local builds"))
	}
	if r.Spec.Source.Type == "snapshot" {
		if buildMode != BuildModeRemote {
			errs = append(errs, fmt.Errorf("spec.source.type snapshot requires spec.build.mode remote"))
		}
		if strings.TrimSpace(r.Spec.Source.ProviderRef) == "" {
			errs = append(errs, fmt.Errorf("spec.source.providerRef is required when spec.source.type is snapshot"))
		}
		if r.Spec.Source.URL != "" {
			errs = append(errs, fmt.Errorf("spec.source.url must be empty when spec.source.type is snapshot"))
		}
	}
	if r.Spec.Source.Type == "marketplace" {
		if r.Spec.Source.MarketplaceRef == nil && strings.TrimSpace(r.Spec.Source.ProviderRef) == "" {
			errs = append(errs, fmt.Errorf("spec.source.marketplaceRef or spec.source.providerRef is required when spec.source.type is marketplace"))
		}
		if r.Spec.Source.MarketplaceRef != nil && (strings.TrimSpace(r.Spec.Source.MarketplaceRef.Publisher) == "" ||
			strings.TrimSpace(r.Spec.Source.MarketplaceRef.Offer) == "" ||
			strings.TrimSpace(r.Spec.Source.MarketplaceRef.SKU) == "" ||
			strings.TrimSpace(r.Spec.Source.MarketplaceRef.Version) == "") {
			errs = append(errs, fmt.Errorf("spec.source.marketplaceRef publisher, offer, sku, and version are required when spec.source.type is marketplace"))
		}
		if r.Spec.Source.URL != "" {
			errs = append(errs, fmt.Errorf("spec.source.url must be empty when spec.source.type is marketplace"))
		}
	}

	if strings.HasPrefix(r.Spec.Source.URL, "https://") {
		// AS-047: SSRF check — source URL must not resolve to a private IP.
		if err := validateNoSSRF("spec.source.url", r.Spec.Source.URL); err != nil {
			errs = append(errs, err)
		}
	} else if r.Spec.Source.URL != "" {
		errs = append(errs, fmt.Errorf("spec.source.url must be an https URL; use spec.source.providerRef for provider-native source references"))
	}
	if r.Spec.Source.ProviderRef != "" && strings.HasPrefix(r.Spec.Source.ProviderRef, "http://") {
		errs = append(errs, fmt.Errorf("spec.source.providerRef must be a provider-native source reference, not an insecure URL"))
	}
	if err := validateSourceCache(r.Spec.Build); err != nil {
		errs = append(errs, err)
	}
	if err := validateBuildNodeIsolation(r.Spec.Build); err != nil {
		errs = append(errs, err)
	}

	// boot_command is only meaningful when booting from an ISO. Reject it for
	// cloud-image and marketplace sources where the VM never shows a boot menu.
	if len(r.Spec.Source.BootCommand) > 0 && r.Spec.Source.Type != "iso" {
		errs = append(errs, fmt.Errorf(
			"spec.source.bootCommand is only supported for source type \"iso\", got %q",
			r.Spec.Source.Type))
	}
	if r.Spec.Source.Installer != nil {
		if r.Spec.Source.Type != "iso" {
			errs = append(errs, fmt.Errorf(
				"spec.source.installer is only supported for source type \"iso\", got %q",
				r.Spec.Source.Type))
		}
		if err := validateInstallerMedia(r.Spec.OS, r.Spec.Source.Installer); err != nil {
			errs = append(errs, err)
		}
	}
	if r.Spec.Build.GuestAccess != nil {
		if buildMode == BuildModeLocal && r.Spec.Source.Type != "iso" {
			errs = append(errs, fmt.Errorf(
				"spec.build.guestAccess is only supported for source type \"iso\", got %q",
				r.Spec.Source.Type))
		}
		if err := validateGuestAccess(r.Spec.OS, r.Spec.Build.GuestAccess, buildMode); err != nil {
			errs = append(errs, err)
		}
	}
	if buildMode == BuildModeRemote {
		for i, p := range r.Spec.Provisioners {
			for _, e := range p.Env {
				if e.ValueFrom != nil {
					errs = append(errs, fmt.Errorf("spec.provisioners[%d].env %q: valueFrom is not supported for spec.build.mode remote", i, e.Name))
				}
			}
		}
	}
	if err := validateProvisionerTypes(r.Spec.Provisioners); err != nil {
		errs = append(errs, err)
	}
	if err := validateProvisionerSources(r.Spec.Provisioners); err != nil {
		errs = append(errs, err)
	}
	if err := validateProvisionerImagePolicy(r.Spec.Provisioners, r.Spec.Build.Security); err != nil {
		errs = append(errs, err)
	}
	if err := validateEvidence(r.Spec.Evidence, r.Spec.Provisioners, buildMode, r.Spec.Source); err != nil {
		errs = append(errs, err)
	}

	// Structural: at least one upload target must be specified.
	if len(r.Spec.Targets) == 0 {
		errs = append(errs, fmt.Errorf("spec.targets must contain at least one entry"))
	}
	if buildMode == BuildModeRemote && len(r.Spec.Targets) != 1 {
		errs = append(errs, fmt.Errorf("spec.build.mode remote currently requires exactly one target"))
	}

	if len(errs) > 0 {
		return nil, joinErrors(errs)
	}
	return nil, nil
}

func (r *VMImage) validateUpdate(old *VMImage) (admission.Warnings, error) {
	if _, err := r.validate(); err != nil {
		return nil, err
	}
	if old == nil || reflect.DeepEqual(old.Spec, r.Spec) {
		return nil, nil
	}
	if old.Status.Phase != PhaseReady && old.Status.Phase != PhaseFailed {
		return nil, fmt.Errorf("spec cannot be changed while VMImage phase is %q; wait for Ready or Failed, then change spec.build.revision", old.Status.Phase)
	}
	if old.Spec.Build.Revision == r.Spec.Build.Revision {
		return nil, fmt.Errorf("terminal VMImage spec changes must change spec.build.revision to request a rebuild")
	}
	return nil, nil
}

func effectiveArtifactStorageType(build BuildSpec) string {
	if build.ArtifactStorage == nil || build.ArtifactStorage.Type == "" {
		return "pvc"
	}
	return build.ArtifactStorage.Type
}

func validateOSSpec(os OSSpec) error {
	switch os.Arch {
	case "", "amd64", "arm64":
		return nil
	default:
		return fmt.Errorf("spec.os.arch must be amd64 or arm64")
	}
}

func validateSourceCache(build BuildSpec) error {
	if build.Cache == nil {
		return nil
	}
	legacyRef := ""
	if build.CacheRef != nil {
		legacyRef = *build.CacheRef
	}
	if legacyRef != "" && build.Cache.Ref != "" && legacyRef != build.Cache.Ref {
		return fmt.Errorf("spec.build.cacheRef and spec.build.cache.ref must reference the same PVC when both are set")
	}
	effectiveRef := build.Cache.Ref
	if effectiveRef == "" {
		effectiveRef = legacyRef
	}
	if effectiveRef == "" {
		return fmt.Errorf("spec.build.cache.ref is required when spec.build.cache is set")
	}
	if build.Cache.TTL != nil && build.Cache.TTL.Duration <= 0 {
		return fmt.Errorf("spec.build.cache.ttl must be greater than zero")
	}
	switch build.Cache.RetainPolicy {
	case "", "Always", "Never":
		return nil
	default:
		return fmt.Errorf("spec.build.cache.retainPolicy must be Always or Never")
	}
}

func validateBuildNodeIsolation(build BuildSpec) error {
	if build.Security == nil || !build.Security.EnableKVM {
		return nil
	}
	if build.NodeSelector["imagebuilder.io/kvm"] != "true" {
		return fmt.Errorf("spec.build.nodeSelector[\"imagebuilder.io/kvm\"] must be \"true\" when spec.build.security.enableKVM=true")
	}
	if build.NodeSelector["imagebuilder.io/dedicated"] != "imagebuilder" {
		return fmt.Errorf("spec.build.nodeSelector[\"imagebuilder.io/dedicated\"] must be \"imagebuilder\" when spec.build.security.enableKVM=true")
	}
	return nil
}

func validateProvisionerTypes(provisioners []ProvisionerSpec) error {
	for i, p := range provisioners {
		if strings.TrimSpace(p.Type) == "" {
			return fmt.Errorf("spec.provisioners[%d].type is required", i)
		}
		if isKnownProvisionerType(p.Type) {
			continue
		}
		if strings.TrimSpace(p.Image) == "" {
			return fmt.Errorf("spec.provisioners[%d].image is required for custom OCI provisioner type %q", i, p.Type)
		}
	}
	return nil
}

func isKnownProvisionerType(typeName string) bool {
	switch typeName {
	case "cloud-init", "shell", "file", "powershell", "sysprep",
		"ansible", "chef", "puppet", "saltstack", "custom", "evidence":
		return true
	default:
		return false
	}
}

func validateEvidence(evidence *EvidenceSpec, provisioners []ProvisionerSpec, buildMode string, source SourceSpec) error {
	evidenceIndexes := make([]int, 0, 1)
	for i, provisioner := range provisioners {
		if provisioner.Type == "evidence" {
			evidenceIndexes = append(evidenceIndexes, i)
		}
	}
	if evidence == nil {
		if len(evidenceIndexes) > 0 {
			return fmt.Errorf("spec.evidence is required when an evidence provisioner is configured")
		}
		return nil
	}
	if buildMode != BuildModeRemote {
		return fmt.Errorf("spec.evidence is currently supported only for spec.build.mode remote")
	}
	if strings.TrimSpace(evidence.RegistryRepository) == "" {
		return fmt.Errorf("spec.evidence.registryRepository is required")
	}
	if strings.Contains(evidence.RegistryRepository, "@sha256:") || strings.Contains(evidence.RegistryRepository, "://") && !strings.HasPrefix(evidence.RegistryRepository, "oci://") {
		return fmt.Errorf("spec.evidence.registryRepository must be an oci:// repository prefix without a digest")
	}
	publisher := strings.TrimSpace(evidence.Publisher)
	switch publisher {
	case "", EvidencePublisherProvider, EvidencePublisherController:
	default:
		return fmt.Errorf("spec.evidence.publisher must be provider or controller, got %q", evidence.Publisher)
	}
	if publisher == EvidencePublisherController {
		if err := validateControllerEvidence(evidence, provisioners, evidenceIndexes); err != nil {
			return err
		}
	}
	if evidence.Required {
		if source.MarketplaceRef != nil && strings.EqualFold(strings.TrimSpace(source.MarketplaceRef.Version), "latest") {
			return fmt.Errorf("spec.source.marketplaceRef.version must be immutable when spec.evidence.required is true")
		}
		if len(evidenceIndexes) != 1 {
			return fmt.Errorf("spec.evidence.required requires exactly one evidence provisioner")
		}
		// ADR-008: the guest publishes, so nothing may change the image after
		// the evidence was collected. ADR-011 (publisher=controller) allows
		// later steps such as a scheduled deprovision that must run last.
		if publisher != EvidencePublisherController && evidenceIndexes[0] != len(provisioners)-1 {
			return fmt.Errorf("the evidence provisioner must be the final spec.provisioners entry")
		}
	}
	for _, index := range evidenceIndexes {
		provisioner := provisioners[index]
		if strings.TrimSpace(provisioner.Inline) == "" && provisioner.Source == nil {
			return fmt.Errorf("spec.provisioners[%d] evidence provisioner requires inline or source content", index)
		}
	}
	return nil
}

var (
	evidenceSubjectNamePattern    = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*$`)
	evidenceSubjectVersionPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
	evidenceCredentialEnvPattern  = regexp.MustCompile(`(?i)(PASSWORD|PASSWD|SECRET|TOKEN|CREDENTIAL|PRIVATE_?KEY|ACCESS_?KEY|API_?KEY|COSIGN_KEY|SAS)`)
	evidenceCredentialURLPattern  = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^/\s:@]+:[^/\s@]+@`)
	evidenceSubjectPlatformMaxLen = 63
	evidenceSubjectNameMaxLen     = 128
)

// validateControllerEvidence enforces the ADR-011 contract: the guest only
// collects evidence into its outbox, so the evidence provisioner must not
// carry credentials, and the controller needs a complete subject.
func validateControllerEvidence(evidence *EvidenceSpec, provisioners []ProvisionerSpec, evidenceIndexes []int) error {
	if !evidence.Required {
		return fmt.Errorf("spec.evidence.publisher controller requires spec.evidence.required true")
	}
	if evidence.SBOMFormat != "cyclonedx-json" {
		return fmt.Errorf("spec.evidence.publisher controller requires spec.evidence.sbomFormat cyclonedx-json, got %q", evidence.SBOMFormat)
	}
	if scanner := strings.TrimSpace(evidence.VulnerabilityScanner); scanner != "" && scanner != "trivy" {
		return fmt.Errorf("spec.evidence.publisher controller requires spec.evidence.vulnerabilityScanner trivy")
	}
	subject := evidence.Subject
	if subject == nil {
		return fmt.Errorf("spec.evidence.subject is required for spec.evidence.publisher controller")
	}
	if len(subject.Name) > evidenceSubjectNameMaxLen || !evidenceSubjectNamePattern.MatchString(subject.Name) {
		return fmt.Errorf("spec.evidence.subject.name %q must be a lowercase OCI repository name component", subject.Name)
	}
	if !evidenceSubjectVersionPattern.MatchString(subject.Version) {
		return fmt.Errorf("spec.evidence.subject.version %q must be a valid OCI tag", subject.Version)
	}
	if len(subject.Platform) > evidenceSubjectPlatformMaxLen || !evidenceSubjectPlatformPattern(subject.Platform) {
		return fmt.Errorf("spec.evidence.subject.platform %q must be a lowercase name such as azure or vsphere-fci-c042", subject.Platform)
	}
	if len(evidenceIndexes) != 1 {
		return fmt.Errorf("spec.evidence.publisher controller requires exactly one evidence provisioner")
	}
	provisioner := provisioners[evidenceIndexes[0]]
	for _, env := range provisioner.Env {
		if env.ValueFrom != nil || evidenceCredentialEnvPattern.MatchString(env.Name) {
			return fmt.Errorf("spec.provisioners[%d] evidence provisioner must not carry credentials (env %q); with publisher controller the guest only collects evidence", evidenceIndexes[0], env.Name)
		}
	}
	if evidenceCredentialURLPattern.MatchString(provisioner.Inline) {
		return fmt.Errorf("spec.provisioners[%d] evidence provisioner must not carry credentials (URL with user information)", evidenceIndexes[0])
	}
	return nil
}

func evidenceSubjectPlatformPattern(platform string) bool {
	return evidenceSubjectNamePattern.MatchString(platform)
}

// ArtifactDeletionPolicy returns the trimmed value of the
// imagebuilder.io/artifact-deletion-policy annotation, Retain when unset.
func (r *VMImage) ArtifactDeletionPolicy() string {
	value := strings.TrimSpace(r.Annotations[ArtifactDeletionPolicyAnnotation])
	if value == "" {
		return ArtifactDeletionPolicyRetain
	}
	return value
}

// DeletesPublishedArtifacts reports whether deleting this VMImage also
// deletes the images it published (ADR-012). Only the exact value Delete does.
func (r *VMImage) DeletesPublishedArtifacts() bool {
	return r.ArtifactDeletionPolicy() == ArtifactDeletionPolicyDelete
}

func validateArtifactDeletionPolicy(policy string) error {
	switch policy {
	case ArtifactDeletionPolicyRetain, ArtifactDeletionPolicyDelete:
		return nil
	default:
		return fmt.Errorf("annotation %s must be %s or %s, got %q", ArtifactDeletionPolicyAnnotation,
			ArtifactDeletionPolicyRetain, ArtifactDeletionPolicyDelete, policy)
	}
}

// PromotedName returns the trimmed value of the imagebuilder.io/promoted-name
// annotation, empty when unset.
func (r *VMImage) PromotedName() string {
	return strings.TrimSpace(r.Annotations[PromotedNameAnnotation])
}

var promotedNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

func validatePromotedName(name string) error {
	if name == "" || promotedNamePattern.MatchString(name) {
		return nil
	}
	return fmt.Errorf("annotation %s must match %s, got %q", PromotedNameAnnotation, promotedNamePattern.String(), name)
}

// ImageVersion returns the logical image version: spec.evidence.subject.version
// when set, otherwise the imagebuilder.io/image-version annotation.
func (r *VMImage) ImageVersion() string {
	if r.Spec.Evidence != nil && r.Spec.Evidence.Subject != nil {
		if version := strings.TrimSpace(r.Spec.Evidence.Subject.Version); version != "" {
			return version
		}
	}
	return strings.TrimSpace(r.Annotations[ImageVersionAnnotation])
}

func validateProvisionerImagePolicy(provisioners []ProvisionerSpec, security *BuildSecuritySpec) error {
	if security == nil || security.ProvisionerImages == nil {
		return nil
	}
	for i, p := range provisioners {
		if p.Image == "" {
			continue
		}
		if err := validateImagePolicy(fmt.Sprintf("spec.provisioners[%d].image", i), p.Image, security.ProvisionerImages); err != nil {
			return err
		}
	}
	return nil
}

func validateProvisionerSources(provisioners []ProvisionerSpec) error {
	for i, p := range provisioners {
		fieldPath := fmt.Sprintf("spec.provisioners[%d].source", i)
		if p.Source == nil {
			continue
		}
		if p.Inline != "" {
			return fmt.Errorf("%s is mutually exclusive with spec.provisioners[%d].inline", fieldPath, i)
		}
		if p.Playbook != "" {
			return fmt.Errorf("%s is mutually exclusive with spec.provisioners[%d].playbook", fieldPath, i)
		}
		if p.Source.Git == nil {
			return fmt.Errorf("%s.git is required when source is set", fieldPath)
		}
		git := p.Source.Git
		if strings.TrimSpace(git.URL) == "" {
			return fmt.Errorf("%s.git.url is required", fieldPath)
		}
		if err := validateNoSSRF(fieldPath+".git.url", git.URL); err != nil {
			return err
		}
		if strings.TrimSpace(git.Ref) == "" {
			return fmt.Errorf("%s.git.ref is required", fieldPath)
		}
		if strings.TrimSpace(git.Path) == "" {
			return fmt.Errorf("%s.git.path is required", fieldPath)
		}
		cleanPath := path.Clean(git.Path)
		if strings.HasPrefix(cleanPath, "/") || cleanPath == ".." || strings.HasPrefix(cleanPath, "../") {
			return fmt.Errorf("%s.git.path must be a relative repository path without '..'", fieldPath)
		}
		if git.Auth != nil && git.Auth.SecretRef != nil {
			if strings.TrimSpace(git.Auth.SecretRef.Name) == "" {
				return fmt.Errorf("%s.git.auth.secretRef.name is required", fieldPath)
			}
		}
		if git.Auth != nil && (git.Auth.TokenPath != "" || git.Auth.UsernamePath != "" || git.Auth.PasswordPath != "") {
			return fmt.Errorf("%s.git.auth runtime credential paths are controller-managed; use secretRef", fieldPath)
		}
	}
	return nil
}

func validateImagePolicy(fieldPath, image string, policy *ImagePolicySpec) error {
	if policy == nil || image == "" {
		return nil
	}
	if policy.RequireDigest || policy.VerifySignature {
		if !strings.Contains(image, "@sha256:") {
			return fmt.Errorf("%s must be pinned by digest when requireDigest or verifySignature is enabled", fieldPath)
		}
	}
	if len(policy.AllowedRegistries) > 0 {
		for _, prefix := range policy.AllowedRegistries {
			prefix = strings.TrimSuffix(prefix, "/")
			if image == prefix || strings.HasPrefix(image, prefix+"/") {
				return nil
			}
		}
		return fmt.Errorf("%s registry is not in spec.build.security.provisionerImages.allowedRegistries", fieldPath)
	}
	return nil
}

func validateInstallerMedia(os OSSpec, installer *InstallerMediaSpec) error {
	switch installer.Type {
	case "nocloud", "autoinstall":
		if os.Family != "linux" {
			return fmt.Errorf("spec.source.installer.type %q requires spec.os.family linux", installer.Type)
		}
		if installer.UserData == "" {
			return fmt.Errorf("spec.source.installer.userData is required for installer type %q", installer.Type)
		}
	case "kickstart":
		if os.Family != "linux" {
			return fmt.Errorf("spec.source.installer.type kickstart requires spec.os.family linux")
		}
		if installer.Kickstart == "" {
			return fmt.Errorf("spec.source.installer.kickstart is required for installer type \"kickstart\"")
		}
	case "preseed":
		if os.Family != "linux" {
			return fmt.Errorf("spec.source.installer.type preseed requires spec.os.family linux")
		}
		if installer.Preseed == "" {
			return fmt.Errorf("spec.source.installer.preseed is required for installer type \"preseed\"")
		}
	case "autounattend":
		if os.Family != "windows" {
			return fmt.Errorf("spec.source.installer.type autounattend requires spec.os.family windows")
		}
		if installer.Autounattend == "" && installer.Windows == nil {
			return fmt.Errorf("spec.source.installer.autounattend or spec.source.installer.windows is required for installer type \"autounattend\"")
		}
		if installer.Windows != nil && installer.Windows.CloudbaseInit != nil &&
			strings.TrimSpace(installer.Windows.CloudbaseInitMSI) == "" {
			return fmt.Errorf("spec.source.installer.windows.cloudbaseInit requires spec.source.installer.windows.cloudbaseInitMsi")
		}
	default:
		return fmt.Errorf("spec.source.installer.type must be nocloud, autoinstall, kickstart, preseed, or autounattend")
	}
	return nil
}

func validateGuestAccess(os OSSpec, access *GuestAccessSpec, buildMode string) error {
	if access.Protocol == "ssh" && access.User != "" {
		if err := guestidentity.ValidateSSHUser(access.User); err != nil {
			return fmt.Errorf("spec.build.guestAccess.user: %w", err)
		}
	}

	if access.Protocol != "ssh" && access.Protocol != "winrm" {
		return fmt.Errorf("spec.build.guestAccess.protocol must be ssh or winrm")
	}
	switch os.Family {
	case "linux":
		if access.Protocol != "ssh" {
			return fmt.Errorf("spec.build.guestAccess.protocol must be ssh when spec.os.family is linux")
		}
	case "windows":
		if access.Protocol != "winrm" {
			return fmt.Errorf("spec.build.guestAccess.protocol must be winrm when spec.os.family is windows")
		}
	}
	if buildMode == BuildModeLocal && access.Host != "" && access.Host != "127.0.0.1" && access.Host != "localhost" {
		return fmt.Errorf("spec.build.guestAccess.host must be 127.0.0.1 or localhost for qemu user networking")
	}
	if access.HostPort < 1 || access.HostPort > 65535 {
		return fmt.Errorf("spec.build.guestAccess.hostPort must be between 1 and 65535")
	}
	if access.GuestPort < 0 || access.GuestPort > 65535 {
		return fmt.Errorf("spec.build.guestAccess.guestPort must be between 1 and 65535 when set")
	}
	if access.Timeout != nil && access.Timeout.Duration <= 0 {
		return fmt.Errorf("spec.build.guestAccess.timeout must be greater than zero")
	}
	if access.Credentials != nil {
		creds := access.Credentials
		if creds.SecretRef != nil && creds.SecretRef.Name == "" {
			return fmt.Errorf("spec.build.guestAccess.credentials.secretRef.name is required")
		}
		if creds.SecretRef != nil && creds.Generate != nil {
			return fmt.Errorf("spec.build.guestAccess.credentials.secretRef and generate are mutually exclusive")
		}
		if creds.Generate != nil {
			if !creds.Generate.SSHKey && !creds.Generate.Password {
				return fmt.Errorf("spec.build.guestAccess.credentials.generate must enable sshKey or password")
			}
			if creds.Generate.PasswordLength != 0 &&
				(creds.Generate.PasswordLength < 20 || creds.Generate.PasswordLength > 128) {
				return fmt.Errorf("spec.build.guestAccess.credentials.generate.passwordLength must be between 20 and 128")
			}
		}
		if creds.Injection != nil {
			switch creds.Injection.Method {
			case "", "none", "cloud-init", "autounattend":
			default:
				return fmt.Errorf("spec.build.guestAccess.credentials.injection.method must be none, cloud-init, or autounattend")
			}
			switch os.Family {
			case "linux":
				if creds.Injection.Method == "autounattend" {
					return fmt.Errorf("spec.build.guestAccess.credentials.injection.method autounattend requires spec.os.family windows")
				}
			case "windows":
				if creds.Injection.Method == "cloud-init" {
					return fmt.Errorf("spec.build.guestAccess.credentials.injection.method cloud-init requires spec.os.family linux")
				}
			}
		}
	}
	if access.WinRM != nil && access.WinRM.InsecureSkipVerify {
		if access.Protocol != "winrm" {
			return fmt.Errorf("spec.build.guestAccess.winrm.insecureSkipVerify is only valid with protocol winrm")
		}
		if access.WinRM.HTTPS != nil && !*access.WinRM.HTTPS {
			return fmt.Errorf("spec.build.guestAccess.winrm.insecureSkipVerify requires winrm.https true")
		}
		if access.Credentials == nil || access.Credentials.Generate == nil || !access.Credentials.Generate.Password {
			return fmt.Errorf("spec.build.guestAccess.winrm.insecureSkipVerify is only allowed for generated ephemeral WinRM bootstrap credentials")
		}
	}
	return nil
}

// joinErrors merges multiple errors into one admission-response-friendly string.
func joinErrors(errs []error) error {
	msg := ""
	for i, e := range errs {
		if i > 0 {
			msg += "; "
		}
		msg += e.Error()
	}
	return fmt.Errorf("%s", msg) //nolint:goerr113
}
