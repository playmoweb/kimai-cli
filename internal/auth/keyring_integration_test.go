//go:build linux && keyring_integration

package auth

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// Run with go test -tags=keyring_integration -run '^TestLinuxSecretService$' -count=1 ./internal/auth.
// The parent never touches a keyring. Re-exec also isolates the native provider from MockInit.
func TestLinuxSecretService(t *testing.T) {
	if root := os.Getenv("KIMAI_TEST_PRIVATE_HOME"); root != "" {
		checkSecretService(t, root)
		return
	}
	// A short, generated ASCII name avoids the Unix socket path limit and
	// makes it safe to embed the socket path in a private bus configuration.
	root, err := os.MkdirTemp("/tmp", "kimai-keyring-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Error(err)
		}
	})
	for _, name := range []string{"home", "run/keyring", "data", "config", "cache", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	// No activation directories: only the daemon started by this test can provide secrets.
	bus := fmt.Sprintf(`<busconfig>
  <type>session</type><listen>unix:path=%s/run/kimai-test-bus</listen><auth>EXTERNAL</auth>
  <policy context="default"><allow send_destination="*"/><allow receive_sender="*"/><allow own="*"/></policy>
</busconfig>`, root)
	conf := filepath.Join(root, "bus.conf")
	if err := os.WriteFile(conf, []byte(bus), 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "/usr/bin/dbus-run-session", "--config-file="+conf, "--",
		exe, "-test.run=^TestLinuxSecretService$", "-test.timeout=20s")
	cmd.Dir = root
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "HOME=" + root + "/home", "TMPDIR=" + root + "/tmp",
		"XDG_RUNTIME_DIR=" + root + "/run", "XDG_DATA_HOME=" + root + "/data",
		"XDG_CONFIG_HOME=" + root + "/config", "XDG_CACHE_HOME=" + root + "/cache",
		"KIMAI_TEST_PRIVATE_HOME=" + root,
	}
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("private D-Bus session: %v\n%s", err, b)
	}
}

func checkSecretService(t *testing.T, root string) {
	t.Helper()
	if !strings.HasPrefix(root, "/tmp/kimai-keyring-") || filepath.Clean(root) != root ||
		os.Getenv("HOME") != root+"/home" || os.Getenv("XDG_RUNTIME_DIR") != root+"/run" ||
		os.Getenv("XDG_CONFIG_HOME") != root+"/config" || os.Getenv("XDG_DATA_HOME") != root+"/data" ||
		!strings.HasPrefix(os.Getenv("DBUS_SESSION_BUS_ADDRESS"), "unix:path="+root+"/run/kimai-test-bus,guid=") {
		t.Fatal("refusing to contact a non-isolated Secret Service")
	}
	daemon := exec.CommandContext(t.Context(), "gnome-keyring-daemon", "--foreground",
		"--components=secrets", "--unlock", "--control-directory", root+"/run/keyring")
	daemon.Stdin = strings.NewReader("disposable-keyring-password")
	daemon.Stderr = os.Stderr
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = daemon.Process.Signal(os.Interrupt)
		_ = daemon.Wait()
	}()
	if err := exec.CommandContext(t.Context(), "gdbus", "wait", "--session", "--timeout", "5", "org.freedesktop.secrets").Run(); err != nil {
		t.Fatalf("Secret Service unavailable: %v", err)
	}

	const base = "https://isolated-kimai.invalid"
	for _, token := range []string{"disposable-test-token", "rotated-test-token"} {
		if err := Save(base, token); err != nil {
			t.Fatal(err)
		}
		got, err := Load()
		if err != nil || got.URL != base || got.Token != token || got.Source != "keyring" {
			t.Fatalf("native keyring read failed: %v", err)
		}
		for _, name := range []string{"config/kimai/connection.json", "data/keyrings/login.keyring"} {
			data, err := os.ReadFile(filepath.Join(root, name))
			if err != nil || bytes.Contains(data, []byte(token)) {
				t.Fatalf("missing file or cleartext token in %s: %v", name, err)
			}
		}
	}
	if err := Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := keyring.Get(service, base); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("expected credential removal, got %v", err)
	}
}
