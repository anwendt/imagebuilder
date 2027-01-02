package sshutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func testAccess(t *testing.T) Access {
	t.Helper()
	workspace := t.TempDir()
	key := filepath.Join(workspace, "key")
	if err := os.WriteFile(key, []byte("not-a-real-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	return Access{WorkspaceDir: workspace, Address: "127.0.0.1", User: "imagebuilder", Port: 2222, KeyPath: key}
}

func TestRejectSSHOptionAndDestinationInjection(t *testing.T) {
	for _, value := range []string{"-oProxyCommand=fixture", "user@other", "user:other", "user\nother", "user other"} {
		t.Run(value, func(t *testing.T) {
			access := testAccess(t)
			access.User = value
			if _, err := SSHArgs(access, "true"); err == nil {
				t.Fatal("unsafe SSH user accepted")
			}
			if _, err := SCPArgs(access, "/input", "/output"); err == nil {
				t.Fatal("unsafe SCP user accepted")
			}
			access = testAccess(t)
			access.Address = value
			if _, err := SSHArgs(access, "true"); err == nil {
				t.Fatal("unsafe SSH address accepted")
			}
		})
	}
}

func TestSSHOptionTerminatorPrecedesDestination(t *testing.T) {
	access := testAccess(t)
	args, err := SSHArgs(access, "printf safe")
	if err != nil {
		t.Fatal(err)
	}
	end := slices.Index(args, "--")
	if end < 0 || !slices.Equal(args[end+1:], []string{access.Address, "printf safe"}) {
		t.Fatalf("unsafe destination boundary: %v", args)
	}
	login := slices.Index(args, "-l")
	if login < 0 || args[login+1] != access.User || login >= end {
		t.Fatalf("missing separate login operand: %v", args)
	}
	// OpenSSH's real parser, without network access or executing a remote command.
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("OpenSSH client unavailable")
	}
	out, err := exec.Command(ssh, append([]string{"-F", os.DevNull, "-G"}, args...)...).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "user imagebuilder\n") || !strings.Contains(string(out), "hostname 127.0.0.1\n") {
		t.Fatalf("OpenSSH parsing: %v: %s", err, out)
	}
}

func TestSCPIPv6AndOptionTerminator(t *testing.T) {
	access := testAccess(t)
	access.Address = "::1"
	args, err := SCPArgs(access, "-fixture", "/tmp/output")
	if err != nil {
		t.Fatal(err)
	}
	end := slices.Index(args, "--")
	if end < 0 || !slices.Equal(args[end+1:], []string{"-fixture", "imagebuilder@[::1]:/tmp/output"}) {
		t.Fatalf("unsafe SCP operands: %v", args)
	}
}
