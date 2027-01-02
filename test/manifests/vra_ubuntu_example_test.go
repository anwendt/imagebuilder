package manifests_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anwendt/imagebuilder/api/v1alpha1"
	"sigs.k8s.io/yaml"
)

func TestUbuntuVRAEvidenceCompactionRetainsPolicyFindings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	input := `{"SchemaVersion":2,"Results":[{"Vulnerabilities":[{"VulnerabilityID":"CVE-EXAMPLE-1","PkgName":"example","Severity":"CRITICAL","FixedVersion":"2.0","Description":"repeated text"},{"VulnerabilityID":"CVE-EXAMPLE-2","PkgName":"example","Severity":"LOW","FixedVersion":""}]}]}`
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("python3", vraExamplePath("scripts/80-compact-report.py"), path).CombinedOutput(); err != nil {
		t.Fatalf("compact report: %v\n%s", err, output)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		SchemaVersion int
		Results       []struct{ Vulnerabilities []map[string]string }
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != 2 || len(report.Results) != 1 || len(report.Results[0].Vulnerabilities) != 2 {
		t.Fatal("compaction must retain report identity and every finding")
	}
	critical := report.Results[0].Vulnerabilities[0]
	if critical["Severity"] != "CRITICAL" || critical["FixedVersion"] != "2.0" || critical["VulnerabilityID"] != "CVE-EXAMPLE-1" {
		t.Fatal("compaction changed policy inputs")
	}
}

func vraExamplePath(name string) string {
	return filepath.Join(repoRoot, "examples", "argocd", "vsphere-ubuntu-vra", name)
}

func readVRAImage(t *testing.T, path string) v1alpha1.VMImage {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var image v1alpha1.VMImage
	if err := yaml.UnmarshalStrict(data, &image); err != nil {
		t.Fatal(err)
	}
	if _, err := image.ValidateCreate(); err != nil {
		t.Fatalf("example fails current VMImage admission: %v", err)
	}
	return image
}

func TestUbuntuVRAExampleIsCurrentAndAdmitted(t *testing.T) {
	if output, err := exec.Command("python3", vraExamplePath("generate.py"), "--check").CombinedOutput(); err != nil {
		t.Fatalf("stale generated example: %v\n%s", err, output)
	}
	image := readVRAImage(t, vraExamplePath("40-vmimage.yaml"))
	if image.Spec.Build.Mode != "remote" || image.ArtifactDeletionPolicy() != "Retain" {
		t.Fatal("example must build remotely and retain the published artifact")
	}
	if image.Spec.Provisioners[0].Type != "file" {
		t.Fatal("guest settings must be delivered through the file provisioner")
	}
	cleanup := image.Spec.Provisioners[len(image.Spec.Provisioners)-1].Inline
	if !strings.Contains(cleanup, "preserve_hostname: false") || !strings.Contains(cleanup, "localhost ip6-localhost") {
		t.Fatal("vRA first-boot hostname/loopback fixes must survive generation")
	}
	var provider v1alpha1.PlatformProvider
	data, err := os.ReadFile(vraExamplePath("20-platformprovider.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.UnmarshalStrict(data, &provider); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.ValidateCreate(); err != nil {
		t.Fatalf("provider example fails admission: %v", err)
	}
	if provider.Spec.Transport.TLS.ServerName != "provider-vsphere.imagebuilder-system.svc" {
		t.Fatal("server identity must match the controller-managed Service")
	}
}

func TestUbuntuVRAControllerEvidenceRemainsBeforeCleanup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.yaml")
	output, err := exec.Command("python3", vraExamplePath("generate.py"),
		"--evidence-repository", "oci://registry.example.org/vmimages", "--out", path).CombinedOutput()
	if err != nil {
		t.Fatalf("render evidence example: %v\n%s", err, output)
	}
	image := readVRAImage(t, path)
	if image.Spec.Evidence == nil || image.Spec.Evidence.Publisher != "controller" || !image.Spec.Evidence.Required {
		t.Fatal("evidence mode must require controller-published evidence")
	}
	count := 0
	for i, step := range image.Spec.Provisioners {
		if step.Type == "evidence" {
			count++
			if i != len(image.Spec.Provisioners)-2 {
				t.Fatal("evidence must be retrieved before final cleanup removes build state")
			}
		}
	}
	if count != 1 {
		t.Fatalf("evidence steps = %d, want 1", count)
	}
}

func TestUbuntuVRARendererRejectsUnsafeGuestSettings(t *testing.T) {
	for _, args := range [][]string{
		{"--automation-user", "root"},
		{"--automation-user", "admin; touch /tmp/injected"},
		{"--apt-proxy", "http://proxy.example.org:3128\"; touch /tmp/injected"},
		{"--apt-proxy", "http://user:password@proxy.example.org:3128"},
		{"--version", "1.0.0\nInjected: value"},
	} {
		commandArgs := append([]string{vraExamplePath("generate.py"), "--out", filepath.Join(t.TempDir(), "image.yaml")}, args...)
		if output, err := exec.Command("python3", commandArgs...).CombinedOutput(); err == nil {
			t.Fatalf("unsafe settings accepted: %q\n%s", args, output)
		}
	}
}

func TestUbuntuVRACloudTemplateCarriesDeploymentCloudConfig(t *testing.T) {
	data, err := os.ReadFile(vraExamplePath("50-vra-cloud-template.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var template struct {
		Resources map[string]struct {
			Type       string `json:"type"`
			Properties struct {
				Image       string `json:"image"`
				CloudConfig string `json:"cloudConfig"`
			} `json:"properties"`
		} `json:"resources"`
	}
	if err := yaml.Unmarshal(data, &template); err != nil {
		t.Fatal(err)
	}
	machine := template.Resources["machine"]
	if machine.Type != "Cloud.vSphere.Machine" || machine.Properties.Image != "${input.imageMapping}" {
		t.Fatal("vRA must select an image mapping, not a build-time OVA URL")
	}
	cloudConfig := strings.NewReplacer("${input.hostname}", "test-vra", "${input.publicKey}", "ssh-ed25519 PUBLICKEY").Replace(machine.Properties.CloudConfig)
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(cloudConfig), &parsed); err != nil {
		t.Fatalf("deployment cloud-config is invalid YAML: %v", err)
	}
	if parsed["hostname"] != "test-vra" || parsed["preserve_hostname"] != false || parsed["ssh_pwauth"] != false {
		t.Fatal("cloud-config must apply the deployment hostname and keep password SSH disabled")
	}
}
