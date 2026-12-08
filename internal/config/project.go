// Package config handles only repository-scoped project and activity defaults.
// A cloned repository cannot select a server, change authentication or bypass confirmations.
package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

type Project struct {
	Project  int `json:"project"`
	Activity int `json:"activity,omitempty"`
}

const filename = ".kimai/config.json"

var errInvalid = errors.New("configuration .kimai/config.json invalide, fournir uniquement un identifiant project positif et éventuellement un identifiant activity positif")

// findRepo stops at the closest checkout, including a worktree or a submodule.
// Never interpret the gitdir pointer in an untrusted .git file.
func findRepo(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	dir, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	for {
		info, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			// A marker in the shared temporary directory could otherwise
			// provide defaults to unrelated checkouts owned by other users.
			parent, err := os.Stat(dir)
			if err != nil {
				return "", err
			}
			if parent.Mode()&os.ModeSticky != 0 && parent.Mode().Perm()&0002 != 0 {
				return "", nil
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				return "", errors.New("marqueur .git non pris en charge")
			}
			return dir, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// Reject duplicate, misspelled or unexpected keys, including case variants.
// The default struct decoder would silently accept some of these.
func decode(r io.Reader) (Project, error) {
	dec := json.NewDecoder(r)
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return Project{}, errInvalid
	}
	var p Project
	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			return Project{}, errInvalid
		}
		var dest *int
		switch name {
		case "project":
			dest = &p.Project
		case "activity":
			dest = &p.Activity
		default:
			return Project{}, errInvalid
		}
		if *dest != 0 || dec.Decode(dest) != nil || *dest <= 0 {
			return Project{}, errInvalid
		}
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') || p.Project == 0 {
		return Project{}, errInvalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return Project{}, errInvalid
	}
	return p, nil
}

// Validate both components before opening any file supplied by the checkout.
// Root also keeps operations inside the repository if a path changes mid-call.
func checkPath(root *os.Root) error {
	dir, err := root.Lstat(".kimai")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !dir.IsDir() {
		return errors.New(".kimai doit être un répertoire local sans lien symbolique")
	}
	info, err := root.Lstat(filename)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 64*1024 {
		return errors.New(".kimai/config.json doit être un fichier ordinaire de 64 Kio maximum")
	}
	return nil
}

// Load reads defaults from the nearest Git root, returning an empty path when absent.
func Load(dir string) (Project, string, error) {
	repo, err := findRepo(dir)
	if err != nil || repo == "" {
		return Project{}, "", err
	}
	root, err := os.OpenRoot(repo)
	if err != nil {
		return Project{}, "", err
	}
	defer root.Close()
	if err := checkPath(root); err != nil {
		return Project{}, "", err
	}
	f, err := root.Open(filename)
	if errors.Is(err, os.ErrNotExist) {
		return Project{}, "", nil
	}
	if err != nil {
		return Project{}, "", err
	}
	defer f.Close()
	p, err := decode(f)
	if err != nil {
		return Project{}, "", err
	}
	return p, filepath.Join(repo, filename), nil
}

// Save writes resolved IDs atomically at the root of the current checkout.
func Save(dir string, p Project) (string, error) {
	if p.Project <= 0 || p.Activity < 0 {
		return "", errInvalid
	}
	repo, err := findRepo(dir)
	if err != nil {
		return "", err
	}
	if repo == "" {
		return "", errors.New("exécuter cette commande dans un dépôt Git")
	}
	root, err := os.OpenRoot(repo)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := checkPath(root); err != nil {
		return "", err
	}
	if err := root.Mkdir(".kimai", 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	temp := ".kimai/.config-" + rand.Text()
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return "", err
	}
	defer root.Remove(temp)
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := errors.Join(enc.Encode(p), f.Close()); err != nil {
		return "", err
	}
	if err := root.Rename(temp, filename); err != nil {
		return "", err
	}
	return filepath.Join(repo, filename), nil
}
