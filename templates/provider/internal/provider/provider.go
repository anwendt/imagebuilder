package provider

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/anwendt/imagebuilder/pkg/provider/sdk"
)

type Provider struct {
	log     *slog.Logger
	uploads sync.Map // provider-owned temporary path -> ProviderConfig name
}

var _ sdk.Provider = (*Provider)(nil)
var _ sdk.RemoteBuildProvider = (*Provider)(nil)
var _ sdk.RemoteBuildCleanupProvider = (*Provider)(nil)

func New() *Provider {
	return &Provider{log: slog.Default().With(slog.String("provider", "example"))}
}

func (p *Provider) Capabilities(context.Context) (sdk.Capabilities, error) {
	return sdk.Capabilities{
		ProviderName:    "example",
		ProviderVersion: "v0.3.0",
		Formats:         []string{"qcow2", "raw"},
		OSFamilies:      []string{"linux", "windows"},
		// Add "remote" after ReconcileRemoteBuild is implemented for your platform.
		BuildModes: []string{"local"},
	}, nil
}

func (p *Provider) ValidateConfig(_ context.Context, config sdk.Config) error {
	if config.ProviderConfigName == "" {
		return fmt.Errorf("provider config name is required")
	}
	if config.Region == "" {
		return fmt.Errorf("spec.region is required")
	}
	if len(config.Credentials) == 0 {
		return fmt.Errorf("credentials are required")
	}
	return nil
}

func (p *Provider) UploadArtifact(ctx context.Context, artifact sdk.ArtifactInfo, body io.Reader, progress sdk.ProgressReporter) (sdk.UploadResult, error) {
	if artifact.ProviderConfigName == "" {
		return sdk.UploadResult{}, fmt.Errorf("provider config name is required")
	}
	if artifact.Format != "qcow2" && artifact.Format != "raw" {
		return sdk.UploadResult{}, fmt.Errorf("unsupported artifact format")
	}
	// Never turn request fields into filesystem paths or overwrite an existing
	// temporary file. Real providers should use owned persistent object storage.
	out, err := os.CreateTemp("", "imagebuilder-provider-example-*."+artifact.Format)
	if err != nil {
		return sdk.UploadResult{}, fmt.Errorf("create upload target: %w", err)
	}
	path := out.Name()
	committed := false
	defer func() {
		_ = out.Close()
		if !committed {
			_ = os.Remove(path)
		}
	}()

	written, err := io.Copy(out, body)
	if err != nil {
		return sdk.UploadResult{}, fmt.Errorf("write upload target: %w", err)
	}
	if err := progress.Report(ctx, sdk.Progress{
		BytesWritten: written,
		TotalBytes:   artifact.TotalSizeBytes,
		Phase:        "verifying",
		Message:      "artifact received",
	}); err != nil {
		return sdk.UploadResult{}, err
	}
	if err := out.Close(); err != nil {
		return sdk.UploadResult{}, fmt.Errorf("close upload target: %w", err)
	}
	p.uploads.Store(path, artifact.ProviderConfigName)
	committed = true
	p.log.Info("artifact uploaded", slog.String("path", path), slog.Int64("bytes", written))
	return sdk.UploadResult{
		ProviderRef: path,
		Metadata:    map[string]string{"path": path},
	}, nil
}

func (p *Provider) RegisterImage(_ context.Context, input sdk.RegisterInput) (sdk.ImageRef, error) {
	if input.ProviderRef == "" {
		return sdk.ImageRef{}, fmt.Errorf("provider ref is required")
	}
	if owner, ok := p.uploads.Load(input.ProviderRef); !ok || owner != input.ProviderConfigName {
		return sdk.ImageRef{}, fmt.Errorf("artifact is not owned by this provider config")
	}
	name := input.ImageName
	if name == "" {
		name = filepath.Base(input.ProviderRef)
	}
	return sdk.ImageRef{
		ID:       "example://" + input.ProviderRef,
		Name:     name,
		Location: input.ProviderConfigName,
		Tags:     input.Tags,
	}, nil
}

func (p *Provider) DeleteArtifact(_ context.Context, input sdk.DeleteInput) (bool, string, error) {
	if input.ProviderRef == "" {
		return false, "no provider ref supplied", nil
	}
	owner, ok := p.uploads.Load(input.ProviderRef)
	if !ok {
		return false, "artifact is not tracked or already deleted", nil
	}
	if owner != input.ProviderConfigName {
		return false, "", fmt.Errorf("artifact is not owned by this provider config")
	}
	if err := os.Remove(input.ProviderRef); err != nil {
		if os.IsNotExist(err) {
			return false, "already deleted", nil
		}
		return false, "", fmt.Errorf("delete artifact: %w", err)
	}
	p.uploads.Delete(input.ProviderRef)
	return true, "deleted", nil
}

func (p *Provider) HealthCheck(context.Context) (string, error) {
	return "ok", nil
}

func (p *Provider) ReconcileRemoteBuild(_ context.Context, input sdk.RemoteBuildInput) (sdk.RemoteBuildResult, error) {
	if input.BuildID == "" {
		return sdk.RemoteBuildResult{}, fmt.Errorf("build id is required")
	}
	if input.ProviderConfigName == "" {
		return sdk.RemoteBuildResult{}, fmt.Errorf("provider config name is required")
	}
	// Remote build implementations must be idempotent for input.BuildID and
	// input.OperationRef. Return an OperationRef as soon as a platform-side VM,
	// instance, task, or workflow exists, and return Done=true only after the
	// final image reference is available. Never include credentials or bootstrap
	// material in OperationRef, Message, image refs, metadata, or logs.
	// Use input.SourceProviderRef for provider-native source identifiers such
	// as AMI IDs, template IDs, Glance UUIDs, or cloud image resource names;
	// input.SourceURL is only for downloadable HTTPS sources.
	// Completed builds should return Hygiene with Status passed, failed, or
	// unknown. Use failed when temporary users, bootstrap credentials, seed
	// media, autologon data, or cloud-init/unattend residues remain.
	return sdk.RemoteBuildResult{}, fmt.Errorf("remote build is not implemented by the example provider")
}

func (p *Provider) CleanupRemoteBuild(_ context.Context, input sdk.RemoteBuildInput) (sdk.RemoteBuildCleanupResult, error) {
	if input.BuildID == "" && input.OperationRef == "" {
		return sdk.RemoteBuildCleanupResult{Cleaned: false, Message: "no remote operation supplied"}, nil
	}
	// Cleanup must be idempotent. It should remove temporary instances, disks,
	// snapshots, uploads, locks, and partial images associated with BuildID or
	// OperationRef. Treat already-deleted resources as success and never include
	// credentials or bootstrap material in the returned message or logs.
	return sdk.RemoteBuildCleanupResult{}, fmt.Errorf("remote build cleanup is not implemented by the example provider")
}
