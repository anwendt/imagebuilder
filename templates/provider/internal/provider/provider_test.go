package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anwendt/imagebuilder/pkg/provider/sdk"
)

type progress struct{}

func (progress) Report(context.Context, sdk.Progress) error { return nil }

func TestUploadAndDeleteStayWithinOwnedArtifacts(t *testing.T) {
	p := New()
	ctx := context.Background()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	if deleted, _, err := p.DeleteArtifact(ctx, sdk.DeleteInput{ProviderRef: outside, ProviderConfigName: "cfg"}); err != nil || deleted {
		t.Fatalf("unowned delete: %t %v", deleted, err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "preserve" {
		t.Fatalf("outside artifact changed: %q %v", data, err)
	}
	if _, err := p.UploadArtifact(ctx, sdk.ArtifactInfo{ProviderConfigName: "../../outside", Format: "../../file"}, strings.NewReader("x"), progress{}); err == nil {
		t.Fatal("path-like format accepted")
	}
	result, err := p.UploadArtifact(ctx, sdk.ArtifactInfo{ProviderConfigName: "../../outside", Format: "raw"}, strings.NewReader("fixture"), progress{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(result.ProviderRef) })
	if !strings.HasPrefix(filepath.Base(result.ProviderRef), "imagebuilder-provider-example-") {
		t.Fatalf("request-controlled path: %q", result.ProviderRef)
	}
	if deleted, _, err := p.DeleteArtifact(ctx, sdk.DeleteInput{ProviderRef: result.ProviderRef, ProviderConfigName: "other"}); err == nil || deleted {
		t.Fatalf("cross-config delete: %t %v", deleted, err)
	}
	if deleted, _, err := p.DeleteArtifact(ctx, sdk.DeleteInput{ProviderRef: result.ProviderRef, ProviderConfigName: "../../outside"}); err != nil || !deleted {
		t.Fatalf("owned delete: %t %v", deleted, err)
	}
	if deleted, _, err := p.DeleteArtifact(ctx, sdk.DeleteInput{ProviderRef: result.ProviderRef, ProviderConfigName: "../../outside"}); err != nil || deleted {
		t.Fatalf("repeated delete: %t %v", deleted, err)
	}
}
