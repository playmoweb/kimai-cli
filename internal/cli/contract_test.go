package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The reference files come from the same two-hour, two-tag example on Kimai
// 2.74.0. Test day boundaries in a non-UTC account against the same totals.
func TestOvernightReportContract(t *testing.T) {
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/timesheets" {
			t.Errorf("unexpected request %s", r.URL)
		}
		readReply(t, w, []any{readEntry(14, "2026-11-29T23:00:00+0100", "2026-11-30T01:00:00+0100", 7200)})
	})
	for _, format := range []string{"plain", "json", "csv"} {
		t.Run(format, func(t *testing.T) {
			file := filepath.Join("..", "..", "testdata", "report."+format)
			expected, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			result := runReadCLI(t, tr, false, "report", "--from", "2026-11-29", "--to", "2026-11-29", "--group-by", "tag", "--"+format)
			if result.exit != 0 || result.stderr != "" || result.stdout != strings.ReplaceAll(string(expected), "\r\n", "\n") {
				t.Errorf("report differs from %s\n%s\n%s", file, result.stdout, result.stderr)
			}
		})
	}
}

func TestSkillExamplesMatchOfflineCatalog(t *testing.T) {
	t.Setenv("KIMAI_URL", "offline")
	file, err := os.ReadFile(filepath.Join("..", "..", "skills", "kimai", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	specs := readData[[]specification](t, runReadCLI(t, nil, false, "commands", "--json"))
	examples := regexp.MustCompile("`(kimai [^`\n]+)`").FindAllStringSubmatch(string(file), -1)
	if len(examples) == 0 {
		t.Fatal("expected documented commands")
	}
	for _, match := range examples {
		line := match[1]
		pos := slices.IndexFunc(specs, func(s specification) bool {
			return line == s.Command || strings.HasPrefix(line, s.Command+" ")
		})
		if pos < 0 {
			t.Errorf("unknown example: %s", line)
			continue
		}
		spec := specs[pos]
		args := append(strings.Fields(spec.Command)[1:], "--help", "--agent")
		help := readData[specification](t, runReadCLI(t, nil, false, args...))
		if help.Command != spec.Command {
			t.Errorf("%s returned help for %s", spec.Command, help.Command)
		}
		for _, word := range strings.Fields(line) {
			if strings.HasPrefix(word, "--") && !slices.ContainsFunc(help.Flags, func(f flagInfo) bool { return "--"+f.Name == word }) {
				t.Errorf("invalid flag %s in %s", word, line)
			}
		}
	}
}
