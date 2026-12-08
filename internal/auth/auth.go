// Package auth stores the personal connection separately from repository defaults.
package auth

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/zalando/go-keyring"
)

const service = "kimai-cli"

var (
	ErrNotLoggedIn = errors.New("aucune connexion enregistrée, utiliser kimai auth login ou définir KIMAI_URL et KIMAI_TOKEN")
	ErrKeyring     = errors.New("trousseau indisponible ou verrouillé, le déverrouiller ou définir KIMAI_URL et KIMAI_TOKEN")
	errURL         = errors.New("adresse Kimai invalide, fournir une URL HTTPS sans identifiants, paramètres ni fragment")
)

type Credentials struct {
	URL    string `json:"url"`
	Token  string `json:"-"`
	Source string `json:"source"`
}

// ValidateURL normalizes the installation URL, not an individual API endpoint.
// Never return a parse error containing the input: it can include a secret.
func ValidateURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(raw, "?#") || strings.Contains(u.Path, "\\") ||
		strings.IndexFunc(u.Path, unicode.IsControl) >= 0 || strings.HasSuffix(u.Host, ":") {
		return "", errURL
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", errURL
		}
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == "." || part == ".." {
			return "", errURL
		}
	}
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/api")
	u.Path = strings.TrimRight(u.Path, "/")
	// Login, Save and Load all validate the same URL. A second suffix would
	// change the destination after the token had already been verified.
	if strings.HasSuffix(u.Path, "/api") {
		return "", errURL
	}
	u.RawPath = ""
	return u.String(), nil
}

func credentials(address, token, source string) (Credentials, error) {
	base, err := ValidateURL(address)
	if err != nil {
		return Credentials{}, err
	}
	if token == "" || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return Credentials{}, errors.New("jeton Kimai vide ou invalide")
	}
	return Credentials{URL: base, Token: token, Source: source}, nil
}

func connectionFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "kimai", "connection.json"), nil
}

type connection struct {
	URL string `json:"url"`
}

func savedURL(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNotLoggedIn
	}
	if err != nil {
		return "", err
	}
	var c connection
	if json.Unmarshal(data, &c) != nil {
		return "", errors.New("configuration personnelle de Kimai invalide")
	}
	return ValidateURL(c.URL)
}

func environment() (string, string, bool) {
	address, hasURL := os.LookupEnv("KIMAI_URL")
	token, hasToken := os.LookupEnv("KIMAI_TOKEN")
	return address, token, hasURL || hasToken
}

// EnvironmentOverridesKeyring includes incomplete and explicitly empty overrides.
func EnvironmentOverridesKeyring() bool {
	_, _, active := environment()
	return active
}

// Load never mixes a process-supplied host with a secret from the keyring.
func Load() (Credentials, error) {
	address, token, active := environment()
	if active {
		if address == "" || token == "" {
			return Credentials{}, errors.New("définir KIMAI_URL et KIMAI_TOKEN ensemble")
		}
		return credentials(address, token, "environment")
	}
	path, err := connectionFile()
	if err != nil {
		return Credentials{}, err
	}
	base, err := savedURL(path)
	if err != nil {
		return Credentials{}, err
	}
	token, err = keyring.Get(service, base)
	if errors.Is(err, keyring.ErrNotFound) {
		return Credentials{}, ErrNotLoggedIn
	}
	if err != nil {
		return Credentials{}, ErrKeyring
	}
	return credentials(base, token, "keyring")
}

// Save is called only after the client has checked the identity on the server.
// The sole field written to disk is the instance URL. The URL also scopes the
// keyring account so that changing the file cannot redirect the stored token.
func Save(address, token string) error {
	c, err := credentials(address, token, "keyring")
	if err != nil {
		return err
	}
	path, err := connectionFile()
	if err != nil {
		return err
	}
	previous, err := savedURL(path)
	if err != nil && !errors.Is(err, ErrNotLoggedIn) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".connection-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(connection{URL: c.URL})
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	if err := keyring.Set(service, c.URL, c.Token); err != nil {
		return ErrKeyring
	}
	if err := os.Rename(f.Name(), path); err != nil {
		if c.URL != previous {
			if cleanupErr := keyring.Delete(service, c.URL); cleanupErr != nil {
				return errors.Join(err, errors.New("échec du retrait du nouveau jeton du trousseau"))
			}
		}
		return err
	}
	if previous != "" && previous != c.URL {
		if err := keyring.Delete(service, previous); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return errors.New("nouvelle connexion enregistrée mais l’ancien jeton reste dans le trousseau")
		}
	}
	return nil
}

// Logout clears the local connection independently of any environment override.
func Logout() error {
	path, err := connectionFile()
	if err != nil {
		return err
	}
	base, err := savedURL(path)
	if errors.Is(err, ErrNotLoggedIn) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := keyring.Delete(service, base); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return ErrKeyring
	}
	return os.Remove(path)
}
