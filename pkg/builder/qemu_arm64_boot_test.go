package builder

import (
	"bufio"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anwendt/imagebuilder/api/v1alpha1"
	"github.com/anwendt/imagebuilder/pkg/plugin/platform"
)

const arm64SmokeISOHash = "a7a629b626a7bb9e72590b5ff37261aea99cf3fa5ddd395ca4681f15465a6f94"

func TestARM64ConsoleWaitsForFreshShellPrompt(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- driveARM64GuestConsole(ctx, client) }()
	if _, err := io.WriteString(server, "firmware progress ### \nlocalhost login:"); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(server)
	if line, err := reader.ReadString('\n'); err != nil || line != "root\n" {
		t.Fatalf("login = %q, %v", line, err)
	}
	if err := server.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.ReadByte(); err == nil {
		t.Fatal("guest command sent before the shell prompt (firmware '#' was mistaken for a prompt)")
	}
	if err := server.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(server, "localhost:~# "); err != nil {
		t.Fatal(err)
	}
	if line, err := reader.ReadString('\n'); err != nil || !strings.Contains(line, "dd of=/dev/vda") {
		t.Fatalf("guest command = %q, %v", line, err)
	}
	if _, err := io.WriteString(server, "ARM64_UNAME=aarch64\n"); err != nil {
		t.Fatal(err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestARM64DefaultFirmwareAndCDROMTransport(t *testing.T) {
	b := NewQEMUISOBackend(QEMUISOBackendOptions{})
	arch, err := qemuArchConfig("arm64", b.qemuSystemPath, b.qemuSystemPathARM64, b.arm64EFICodePath)
	if err != nil {
		t.Fatal(err)
	}
	args := qemuSystemArgs(arch, "/installer.iso", "/disk.qcow2", "/qmp", []string{"/seed1.iso", "/seed2.iso"}, GuestAccess{}, false, false)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-bios " + defaultARM64EFICodePath,
		"virtio-blk-device,drive=os-disk,bootindex=2",
		"virtio-scsi-device,id=install-scsi",
		"scsi-cd,drive=installer,bus=install-scsi.0,bootindex=1",
		"scsi-cd,drive=seed-0,bus=install-scsi.0",
		"scsi-cd,drive=seed-1,bus=install-scsi.0",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	for _, arg := range args {
		if arg == "-cdrom" || arg == "-boot" {
			t.Fatalf("ARM64 must not use implicit legacy media/boot order: %s", joined)
		}
	}
}

// TestQEMUARM64ISORealGuest runs only inside an explicitly selected builder
// candidate. It boots Linux through the production backend (not hand-built
// QEMU arguments), reads the supplementary ISO and writes the installed disk.
func TestQEMUARM64ISORealGuest(t *testing.T) {
	isoPath := os.Getenv("ARM64_SMOKE_ISO")
	if isoPath == "" {
		t.Skip("set ARM64_SMOKE_ISO; see hack/test-arm64-builder.sh")
	}
	iso, err := os.Open(isoPath)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	_, readErr := io.Copy(hash, iso)
	closeErr := iso.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read fixture: %v / %v", readErr, closeErr)
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != arm64SmokeISOHash {
		t.Fatal("ARM64 guest ISO checksum mismatch")
	}
	workspace := t.TempDir()
	seed := filepath.Join(workspace, "cloud-init")
	if err := os.Mkdir(seed, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"user-data": "ARM64_SEED_OK", "meta-data": "instance-id: arm64-smoke\n"} {
		if err := os.WriteFile(filepath.Join(seed, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	serialPath := filepath.Join(workspace, "serial.sock")
	consoleResult := make(chan error, 1)
	go func() {
		err := runARM64GuestConsole(ctx, serialPath)
		if err != nil {
			cancel()
		}
		consoleResult <- err
	}()
	backend := NewQEMUISOBackend(QEMUISOBackendOptions{Runner: arm64SerialRunner{path: serialPath}, DiskSize: "16M"})
	artifact, buildErr := backend.Build(ctx, BackendRequest{
		BuildRequest: BuildRequest{WorkspaceDir: workspace, Image: &v1alpha1.VMImage{Spec: v1alpha1.VMImageSpec{
			OS: v1alpha1.OSSpec{Family: "linux", Arch: "arm64"}, Source: v1alpha1.SourceSpec{Type: "iso"},
		}}},
		Source: &SourceArtifact{Path: isoPath}, Format: platform.FormatRaw,
	})
	if buildErr != nil {
		cancel()
	}
	consoleErr := <-consoleResult
	if buildErr != nil || consoleErr != nil {
		t.Fatalf("ARM64 guest boot failed: backend=%v; console=%v", buildErr, consoleErr)
	}
	f, err := os.Open(artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	marker := make([]byte, len("IMAGEBUILDER_ARM64_GUEST_OK"))
	if _, err := io.ReadFull(f, marker); err != nil || string(marker) != "IMAGEBUILDER_ARM64_GUEST_OK" {
		t.Fatalf("Linux did not write the converted target disk: %q, %v", marker, err)
	}
	t.Log("ARM64 Linux boot, seed CD-ROM read, target disk write and raw conversion passed")
}

type arm64SerialRunner struct {
	ExecRunner
	path string
}

func (r arm64SerialRunner) Start(ctx context.Context, cmd Command) (CommandProcess, error) {
	// Observability and network isolation only; boot/storage/firmware arguments
	// come unchanged from the production backend. No KVM or host network needed.
	cmd.Args = append(cmd.Args, "-serial", "unix:"+r.path+",server=on,wait=off", "-nic", "none")
	return r.ExecRunner.Start(ctx, cmd)
}

func runARM64GuestConsole(ctx context.Context, path string) error {
	var conn net.Conn
	for conn == nil {
		var err error
		conn, err = (&net.Dialer{}).DialContext(ctx, "unix", path)
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	defer conn.Close()
	return driveARM64GuestConsole(ctx, conn)
}

func driveARM64GuestConsole(ctx context.Context, conn net.Conn) error {
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	// Cancellation must also interrupt an established socket after QEMU fails.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	var transcript strings.Builder
	buffer := make([]byte, 4096)
	stage := 0
	stageStart := 0
	for {
		n, err := conn.Read(buffer)
		transcript.Write(buffer[:n])
		output := transcript.String()
		// BusyBox's line editor asks for the terminal cursor position. Answer
		// as a minimal serial terminal before sending the shell command.
		if strings.Contains(string(buffer[:n]), "\x1b[6n") {
			if _, err := io.WriteString(conn, "\x1b[1;1R"); err != nil {
				return err
			}
		}
		if stage == 0 && strings.Contains(output, "login:") {
			fmt.Println("ARM64 smoke: Linux reached the login console")
			if _, err := io.WriteString(conn, "root\n"); err != nil {
				return err
			}
			stage = 1
			stageStart = transcript.Len()
		}
		if stage == 1 && strings.Contains(output[stageStart:], "# ") {
			fmt.Println("ARM64 smoke: verifying seed media and guest disk I/O")
			command := "set -eu; printf 'ARM64_UNAME=%s\\n' \"$(uname -m)\"; mkdir -p /mnt/seed; mount -t iso9660 /dev/sr1 /mnt/seed; test \"$(cat /mnt/seed/user-data)\" = ARM64_SEED_OK; printf IMAGEBUILDER_ARM64_GUEST_OK | dd of=/dev/vda bs=1 conv=notrunc; sync; poweroff\n"
			if _, err := io.WriteString(conn, command); err != nil {
				return err
			}
			stage = 2
		}
		if err != nil {
			if err == io.EOF && stage == 2 && strings.Contains(output, "ARM64_UNAME=aarch64") {
				return nil
			}
			if len(output) > 4000 {
				output = output[len(output)-4000:]
			}
			return fmt.Errorf("guest serial stage %d: %w; tail: %s", stage, err, output)
		}
		if transcript.Len() > 1<<20 {
			return fmt.Errorf("guest console exceeded 1 MiB")
		}
	}
}
