package auth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

const (
	instance = "https://kimai.example.com/dev"
	secret   = "token-not-for-logs"
)

func isolate(t *testing.T) string {
	t.Helper()
	keyring.MockInit()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("AppData", home)
	for _, name := range []string{"KIMAI_TOKEN", "KIMAI_URL"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	path, err := connectionFile()
	if err != nil || !strings.HasPrefix(path, home) {
		t.Fatalf("expected isolated config, got %q (%v)", path, err)
	}
	return path
}

func TestValidateURL(t *testing.T) {
	for input, want := range map[string]string{
		"https://example.org/":             "https://example.org",
		"https://example.org/api":          "https://example.org",
		" https://example.org/kimai/api/ ": "https://example.org/kimai",
		"HTTPS://[::1]:8080/workspace/":    "https://[::1]:8080/workspace",
		"https://example.org/a%20b":        "https://example.org/a%20b",
	} {
		got, err := ValidateURL(input)
		if err != nil || got != want {
			t.Errorf("ValidateURL(%q) = %q, %v, want %q", input, got, err, want)
		}
		if again, err := ValidateURL(got); err != nil || again != got {
			t.Errorf("revalidating %q changed the destination to %q (%v)", got, again, err)
		}
	}
	for _, s := range []string{"", "https:", "http://example.org", "https://:123",
		"https://me:" + secret + "@example.org", instance + "?token=" + secret,
		instance + "#" + secret, instance + "/%2E%2e/path", instance + "/foo%5cbar",
		"https://example.org:0", "https://example.org:65536", "https://example.org:bad",
		"https://example.org:/" + secret, instance + "/%00", "https://bad host/" + secret} {
		got, err := ValidateURL(s)
		if err == nil || got != "" || strings.Contains(err.Error(), secret) {
			t.Errorf("expected a safe rejection for %q, got %q %v", s, got, err)
		}
	}
}

func TestRejectRepeatedAPISuffixBeforeSaving(t *testing.T) {
	isolate(t)
	if err := Save(instance, secret); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"/api/api", "/api//api/", "/api/%61pi", "/api/api/api/"} {
		if _, err := ValidateURL(instance + suffix); err == nil {
			t.Errorf("accepted ambiguous URL suffix %q", suffix)
		}
		if err := Save(instance+suffix, "other-token"); err == nil {
			t.Errorf("saved ambiguous URL suffix %q", suffix)
		}
	}
	if c, err := Load(); err != nil || c.URL != instance || c.Token != secret {
		t.Fatal("an ambiguous URL changed the saved connection")
	}
}

func TestLoginLoadAndLogout(t *testing.T) {
	path := isolate(t)
	if _, err := Load(); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("missing connection: %v", err)
	}
	if err := Save(instance+"/api/", secret); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"url":"`+instance+`"}`+"\n" {
		t.Fatalf("connection metadata = %q, %v", data, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal("connection metadata should be private")
		}
	}
	c, err := Load()
	if err != nil || c != (Credentials{URL: instance, Token: secret, Source: "keyring"}) {
		t.Fatalf("keyring load failed: %v", err)
	}
	payload, err := json.Marshal(c)
	if err != nil || strings.Contains(string(payload), secret) {
		t.Fatal("credentials serialized a secret")
	}
	if err := Save(instance, "replacement"); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(); err != nil || c.Token != "replacement" {
		t.Fatalf("rotation failed: %v", err)
	}
	newURL := "https://other.example.com"
	if err := Save(newURL, "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := keyring.Get(service, instance); !errors.Is(err, keyring.ErrNotFound) {
		t.Error("old secret still present")
	}
	for range 2 {
		if err := Logout(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := keyring.Get(service, newURL); !errors.Is(err, keyring.ErrNotFound) {
		t.Error("current secret still present")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("connection file still present")
	}
}

func TestEnvironmentIsAllOrNothing(t *testing.T) {
	path := isolate(t)
	if err := Save(instance, secret); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KIMAI_URL", "https://other.example.com")
	if c, err := Load(); err == nil || c.Token != "" {
		t.Fatal("a URL override must not reuse a saved token")
	}
	t.Setenv("KIMAI_TOKEN", "from-env")
	t.Setenv("KIMAI_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("a token override must not reuse a saved URL")
	}
	t.Setenv("KIMAI_URL", "https://other.example.com/api")
	if err := Logout(); err != nil {
		t.Fatal(err)
	}
	keyring.MockInitWithError(errors.New("locked"))
	c, err := Load()
	if err != nil || c.Source != "environment" || c.URL != "https://other.example.com" || c.Token != "from-env" {
		t.Fatalf("environment did not bypass keyring: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("environment credentials persisted")
	}
}

func TestUnavailableKeyring(t *testing.T) {
	path := isolate(t)
	keyring.MockInitWithError(errors.New("backend included " + secret))
	if err := Save(instance, secret); !errors.Is(err, ErrKeyring) || strings.Contains(err.Error(), secret) {
		t.Fatalf("wrong keyring failure: %v", err)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 0 {
		t.Fatal("unexpected fallback file")
	}
	if err := os.WriteFile(path, []byte(`{"url":"`+instance+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); !errors.Is(err, ErrKeyring) {
		t.Fatalf("read: %v", err)
	}
	if err := Logout(); !errors.Is(err, ErrKeyring) {
		t.Fatalf("logout: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("logout should keep the reference when the keyring is unreachable")
	}
	keyring.MockInit()
	if _, err := Load(); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("missing remote credential: %v", err)
	}
	if err := Logout(); err != nil {
		t.Fatalf("stale config cleanup: %v", err)
	}
}

func TestRejectInvalidAndMisdirectedCredentials(t *testing.T) {
	path := isolate(t)
	for _, token := range []string{"", " ", "line\nbreak", "a\x00b", "Bearer other"} {
		if err := Save(instance, token); err == nil {
			t.Error("invalid token accepted")
		}
	}
	if err := Save(instance, secret); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{`{"url":"https://other.example.com"}`, "{", `{"url":"http://example.org"}`} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if c, err := Load(); err == nil || c.Token != "" {
			t.Error("invalid or modified instance received a token")
		}
	}
}
