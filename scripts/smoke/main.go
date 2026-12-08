// Command smoke checks the packaged executable against a loopback HTTPS API.
// It never installs certificates or opens the user's keyring.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"
)

const token = "smoke-test-only"

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./scripts/smoke <kimai executable>")
	}
	if err := check(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func check(binary string) error {
	var connected, requested atomic.Bool
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested.Store(true)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/users/me":
			io.WriteString(w, `{"id":7,"username":"smoke","timezone":"Europe/Paris"}`)
		case "/api/timesheets/active":
			io.WriteString(w, `[{"id":142,"user":7,"begin":"2025-01-01T10:00:00+0100","end":null,"project":42,"activity":12},{"id":143,"user":8,"begin":"2025-01-01T11:00:00+0100","end":null}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0) // The first TLS handshake must fail.
	s.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		connected.Store(true)
		return nil, nil
	}}
	s.StartTLS()
	defer s.Close()

	run := func(cert string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, "status", "--json")
		cmd.Env = append(os.Environ(), "KIMAI_URL="+s.URL, "KIMAI_TOKEN="+token, "NO_PROXY=*")
		if cert != "" {
			cmd.Env = append(cmd.Env, "SSL_CERT_FILE="+cert)
		}
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if bytes.Contains(out, []byte(token)) {
			return fmt.Errorf("status exposed the test token")
		}
		var result struct {
			OK   bool   `json:"ok"`
			Code string `json:"code"`
			Data []struct {
				ID int `json:"id"`
			} `json:"data"`
		}
		if decodeErr := json.Unmarshal(out, &result); decodeErr != nil {
			return fmt.Errorf("status returned invalid JSON (%v): %w", err, decodeErr)
		}
		if cert == "" {
			if err == nil || result.OK || result.Code != "network" || !connected.Load() || requested.Load() {
				return fmt.Errorf("expected TLS rejection before any authenticated request, got %q", result.Code)
			}
			fmt.Println("status rejected untrusted HTTPS certificate")
			return nil
		}
		if err != nil || !result.OK || len(result.Data) != 1 || result.Data[0].ID != 142 || !requested.Load() {
			return fmt.Errorf("expected only the active entry of user 7, got %q (%v)", result.Code, err)
		}
		fmt.Println("status authenticated and returned only the current user's active entry")
		return nil
	}

	if err := run(""); err != nil {
		return err
	}
	// macOS and Windows use the system trust store. Exercise successful reads
	// in Go tests there rather than modifying either machine's trust settings.
	if runtime.GOOS != "linux" {
		return nil
	}
	dir, err := os.MkdirTemp("", "kimai-smoke-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cert := filepath.Join(dir, "loopback.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}), 0600); err != nil {
		return err
	}
	return run(cert)
}
