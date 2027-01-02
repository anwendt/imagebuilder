package shell_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anwendt/imagebuilder/api/v1alpha1"
	"github.com/anwendt/imagebuilder/pkg/provisioner"
	"github.com/anwendt/imagebuilder/pkg/provisioner/shell"
	"github.com/anwendt/imagebuilder/pkg/provisioner/sshutil"
)

func TestProvisioner_Run_ExecutesSSHWithHardenedOptions(t *testing.T) {
	workspace := t.TempDir()
	keyPath := filepath.Join(workspace, "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	runner := &recordingShellRunner{}
	p := shell.Provisioner{Runner: runner}

	if _, err := p.Run(context.Background(), &provisioner.RunRequest{
		WorkspaceDir: workspace,
		Protocol:     "ssh",
		VMAddress:    "127.0.0.1",
		VMUser:       "imagebuilder",
		SSHPort:      2222,
		SSHKeyPath:   keyPath,
		Spec: v1alpha1.ProvisionerSpec{
			Type:   "shell",
			Inline: "sudo systemctl enable nginx",
		},
	}); err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if runner.command.Name != "ssh" {
		t.Fatalf("command = %#v", runner.command)
	}
	if !containsString(runner.command.Args, "BatchMode=yes") ||
		!containsString(runner.command.Args, "PasswordAuthentication=no") ||
		!containsString(runner.command.Args, "StrictHostKeyChecking=accept-new") ||
		!containsString(runner.command.Args, "imagebuilder") || !containsString(runner.command.Args, "127.0.0.1") ||
		!containsString(runner.command.Args, "sudo systemctl enable nginx") {
		t.Fatalf("ssh args = %#v", runner.command.Args)
	}
}

func TestProvisioner_Run_RejectsWorldReadableKey(t *testing.T) {
	workspace := t.TempDir()
	keyPath := filepath.Join(workspace, "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("key"), 0o644); err != nil {
		t.Fatalf("write key: %v", err)
	}
	p := shell.Provisioner{Runner: &recordingShellRunner{}}

	if _, err := p.Run(context.Background(), &provisioner.RunRequest{
		WorkspaceDir: workspace,
		Protocol:     "ssh",
		VMAddress:    "127.0.0.1",
		VMUser:       "imagebuilder",
		SSHPort:      2222,
		SSHKeyPath:   keyPath,
		Spec:         v1alpha1.ProvisionerSpec{Type: "shell", Inline: "echo ok"},
	}); err == nil {
		t.Fatal("Run should reject world-readable private key")
	}
}

func TestProvisionerRunPassesQuotedLiteralEnvironmentToGuest(t *testing.T) {
	workspace := t.TempDir()
	keyPath := filepath.Join(workspace, "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &recordingShellRunner{}
	p := shell.Provisioner{Runner: runner}
	_, err := p.Run(context.Background(), &provisioner.RunRequest{
		WorkspaceDir: workspace, Protocol: "ssh", VMAddress: "127.0.0.1", VMUser: "imagebuilder", SSHPort: 2222, SSHKeyPath: keyPath,
		Spec: v1alpha1.ProvisionerSpec{Type: "shell", Inline: "echo ready", Env: []v1alpha1.EnvVar{{Name: "AGENT_URL", Value: "https://example.test/a'b"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(runner.command.Args, "\n")
	if !strings.Contains(joined, `export AGENT_URL='https://example.test/a'"'"'b'`) || !strings.Contains(joined, "echo ready") {
		t.Fatalf("ssh command did not contain safely quoted environment: %s", joined)
	}
}

func TestProvisionerRejectsSecretBackedInProcessEnvironment(t *testing.T) {
	p := shell.Provisioner{}
	err := p.Validate(context.Background(), v1alpha1.ProvisionerSpec{Type: "shell", Inline: "echo ready", Env: []v1alpha1.EnvVar{{Name: "TOKEN", ValueFrom: &v1alpha1.EnvVarSource{SecretKeyRef: &v1alpha1.SecretKeyRef{Name: "secret", Key: "token"}}}}})
	if err == nil {
		t.Fatal("secret-backed in-process environment must fail closed")
	}
}

type recordingShellRunner struct {
	command sshutil.Command
}

func (r *recordingShellRunner) Run(_ context.Context, cmd sshutil.Command) error {
	r.command = cmd
	return nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
