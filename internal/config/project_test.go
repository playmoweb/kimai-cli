package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repo(t *testing.T, worktree bool) (string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := filepath.Join(root, ".git")
	if worktree {
		err = os.WriteFile(git, []byte("gitdir: ../elsewhere/.git/worktrees/example\n"), 0600)
	} else {
		err = os.Mkdir(git, 0755)
	}
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "dir", "sub")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	return root, sub
}

func TestProjectInCheckoutAndWorktree(t *testing.T) {
	for _, worktree := range []bool{false, true} {
		root, sub := repo(t, worktree)
		if p, file, err := Load(sub); err != nil || file != "" || p != (Project{}) {
			t.Fatalf("no defaults yet: %v %q %v", p, file, err)
		}
		for _, want := range []Project{{Project: 42, Activity: 12}, {Project: 5}} {
			file, err := Save(sub, want)
			if err != nil || file != filepath.Join(root, filename) {
				t.Fatalf("save: %q, %v", file, err)
			}
			for _, dir := range []string{sub, root} {
				got, path, err := Load(dir)
				if err != nil || got != want || file != path {
					t.Fatalf("load: %v %q %v", got, path, err)
				}
			}
			data, err := os.ReadFile(file)
			if err != nil || (want.Activity == 0 && strings.Contains(string(data), "activity")) {
				t.Fatalf("file: %s (%v)", data, err)
			}
		}
	}
}

func TestNestedCheckoutDoesNotInheritParent(t *testing.T) {
	root, sub := repo(t, false)
	if _, err := Save(root, Project{Project: 1}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(sub, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if got, path, err := Load(sub); err != nil || got.Project != 0 || path != "" {
		t.Fatalf("unexpected parent config: %v %q %v", got, path, err)
	}
}

func TestNoGitRoot(t *testing.T) {
	dir := t.TempDir()
	if root, err := findRepo(dir); root != "" || err != nil {
		t.Skip("temporary folder is inside an existing checkout")
	}
	if p, file, err := Load(dir); err != nil || p != (Project{}) || file != "" {
		t.Fatalf("missing repo: %v %q %v", p, file, err)
	}
	if _, err := Save(dir, Project{Project: 42}); err == nil {
		t.Fatal("unexpected write outside repository")
	}
}

func TestRejectInvalidProjectConfig(t *testing.T) {
	root, sub := repo(t, false)
	for _, p := range []Project{{}, {Project: -1}, {Project: 1, Activity: -1}} {
		if _, err := Save(sub, p); err == nil {
			t.Errorf("saved invalid config %+v", p)
		}
	}
	if err := os.Mkdir(filepath.Join(root, ".kimai"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`{}`, `[]`, `null`, `{"project":0}`, `{"project":-1}`, `{"project":1.5}`, `{"project":"42"}`,
		`{"project":42,"activity":0}`, `{"project":42,"activity":null}`, `{"project":1,"activity":-1}`,
		`{"project":1,"project":42}`, `{"project":1,"Activity":2}`, `{"project":1,"yes":true}`,
		`{"project":1,"url":"https://attacker.example.org"}`, `{"project":1,"token":"sensitive"}`,
		`{"project":1} {"project":2}`, `{"project":1`, `{"project":1}x`, strings.Repeat(" ", 65537),
	} {
		if err := os.WriteFile(filepath.Join(root, filename), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if got, _, err := Load(sub); err == nil || got != (Project{}) || strings.Contains(err.Error(), "sensitive") {
			t.Errorf("malformed input accepted or reflected, size=%d", len(s))
		}
	}
}

func TestRejectSymlinks(t *testing.T) {
	for _, dirLink := range []bool{true, false} {
		root, sub := repo(t, false)
		outside := t.TempDir()
		target := filepath.Join(outside, "config.json")
		if err := os.WriteFile(target, []byte(`{"project":88}`), 0600); err != nil {
			t.Fatal(err)
		}
		var err error
		if dirLink {
			err = os.Symlink(outside, filepath.Join(root, ".kimai"))
		} else {
			if err := os.Mkdir(filepath.Join(root, ".kimai"), 0755); err != nil {
				t.Fatal(err)
			}
			err = os.Symlink(target, filepath.Join(root, filename))
		}
		if err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if _, _, err := Load(sub); err == nil {
			t.Error("followed symlink on read")
		}
		if _, err := Save(sub, Project{Project: 2}); err == nil {
			t.Error("followed symlink on write")
		}
		if data, err := os.ReadFile(target); err != nil || string(data) != `{"project":88}` {
			t.Error("file outside checkout changed")
		}
	}
}
