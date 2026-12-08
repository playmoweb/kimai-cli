//go:build (darwin || windows) && keyring_integration

package auth

import (
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// Only run on disposable GitHub-hosted machines. The macOS workflow selects
// an unlocked temporary keychain before starting the test.
func TestHostedRunnerKeyring(t *testing.T) {
	temp := os.Getenv("RUNNER_TEMP")
	if os.Getenv("CI") != "true" || os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("native keyring test requires a disposable GitHub Actions runner")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || !filepath.IsAbs(temp) {
		t.Fatal("refusing to access a non-hosted runner or an unverified temporary directory")
	}
	// Other tests replace the global go-keyring provider with an in-memory
	// mock. Always use a fresh process, even when running the entire suite.
	if os.Getenv("KIMAI_TEST_NATIVE_CHILD") != "1" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestHostedRunnerKeyring$", "-test.timeout=30s")
		cmd.Env = append(os.Environ(), "KIMAI_TEST_NATIVE_CHILD=1")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("native keyring: %v\n%s", err, b)
		}
		return
	}

	root := filepath.Join(temp, "kimai-test-home")
	if runtime.GOOS == "darwin" {
		// Changing HOME here would hide the temporary keychain selected by CI.
		if os.Getenv("HOME") != root {
			t.Fatal("expected the isolated macOS keychain home")
		}
	} else {
		root = t.TempDir()
		t.Setenv("HOME", root)
		t.Setenv("AppData", root)
	}
	for _, k := range []string{"KIMAI_URL", "KIMAI_TOKEN"} {
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	path, err := connectionFile()
	if err != nil || !strings.HasPrefix(path, root+string(filepath.Separator)) {
		t.Fatal("refusing to use a configuration outside the temporary directory")
	}
	base := "https://kimai-" + strings.ToLower(rand.Text()) + ".invalid"
	if _, err := keyring.Get(service, base); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("expected a fresh credential name, got %v", err)
	}
	t.Cleanup(func() {
		if err := keyring.Delete(service, base); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			t.Errorf("cleaning up test credential: %v", err)
		}
	})
	for range 2 {
		token := "disposable-" + rand.Text()
		if err := Save(base, token); err != nil {
			t.Fatal(err)
		}
		if stored, err := keyring.Get(service, base); err != nil || stored != token {
			t.Fatalf("native credential read failed: %v", err)
		}
		if got, err := Load(); err != nil || got != (Credentials{URL: base, Token: token, Source: "keyring"}) {
			t.Fatalf("application credential read failed: %v", err)
		}
		files, err := os.ReadDir(filepath.Dir(path))
		if err != nil || len(files) != 1 || files[0].Name() != filepath.Base(path) {
			t.Fatalf("unexpected files in the configuration directory: %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != `{"url":"`+base+`"}`+"\n" {
			t.Fatalf("expected only the connection URL on disk: %v", err)
		}
	}
	if err := Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := keyring.Get(service, base); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("expected credential removal, got %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected connection metadata removal, got %v", err)
	}
}
