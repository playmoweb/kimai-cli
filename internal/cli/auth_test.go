package cli

import (
	"os"
	"strings"
	"testing"
)

func TestLoginRefusesEnvironmentOverrideBeforePrompt(t *testing.T) {
	for _, name := range []string{"KIMAI_URL", "KIMAI_TOKEN"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	for name, env := range map[string]map[string]string{
		"both":        {"KIMAI_URL": "https://a.example", "KIMAI_TOKEN": readTestToken},
		"only URL":    {"KIMAI_URL": "https://a.example"},
		"only token":  {"KIMAI_TOKEN": readTestToken},
		"empty token": {"KIMAI_TOKEN": ""},
	} {
		t.Run(name, func(t *testing.T) {
			for key, value := range env {
				t.Setenv(key, value)
			}
			result := runReadCLI(t, nil, true, "auth", "login")
			if result.exit != 3 || result.stdout != "" || !strings.Contains(result.stderr, "priorité") ||
				strings.Contains(result.stderr, "Adresse HTTPS") || strings.Contains(result.stderr, "Jeton API") {
				t.Fatalf("expected a warning before any prompt, got %+v", result)
			}
			runReadCLI(t, nil, false, "auth", "login", "--url", "https://b.example").envelope(t, "authentication")
		})
	}
	if result := runReadCLI(t, nil, true, "auth", "login"); !strings.Contains(result.stderr, "Adresse HTTPS") {
		t.Fatalf("login should prompt without overrides, got %+v", result)
	}
}
