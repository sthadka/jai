package cli

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/sthadka/jai/v8/pkg/config"
	"github.com/sthadka/jai/v8/pkg/core"
	"github.com/sthadka/jai/v8/pkg/jira"
	db "github.com/sthadka/jai/v8/pkg/store"
)

func TestServeStartsHTTPWhenJiraHangs(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	jiraSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer jiraSrv.Close()

	// Pick an unused local port for MCP HTTP transport.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	cfg := fmt.Sprintf(`jira:
  url: %s
  email: me@example.com
  token: dummy
db:
  path: %s
sync_sources:
  - name: proj
    jql: project = PROJ
`, jiraSrv.URL, filepath.Join(dir, "jai.db"))
	if err := os.WriteFile(cfgPath, []byte(cfg), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app := &CLI{}
	defer func() {
		if app.engine != nil {
			_ = app.engine.Close()
		}
	}()
	root := &cobra.Command{Use: "jai"}
	bindRoot(root, app)
	root.AddCommand(serveCmd)
	root.SetArgs([]string{"--config", cfgPath, "serve", "--transport", "http", "--port", fmt.Sprintf("%d", port)})

	errCh := make(chan error, 1)
	go func() {
		errCh <- root.ExecuteContext(ctx)
	}()

	// MCP HTTP server must bind and accept connections promptly even though
	// Jira hangs indefinitely.
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(2 * time.Second)
	connected := false
	for time.Now().Before(deadline) {
		conn, derr := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			connected = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if !connected {
		t.Fatalf("serveCmd did not bind %s within 2s while Jira hung", addr)
	}
}

func TestGatherPrimeBoundsHangingAuth(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	jiraSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer jiraSrv.Close()

	dbPath := filepath.Join(t.TempDir(), "prime.db")
	st, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	cfg := config.Defaults()
	cfg.Jira.URL = jiraSrv.URL
	cfg.DB.Path = dbPath
	client := jira.New(jiraSrv.URL, "me@example.com", "dummy", 10)
	app := &CLI{engine: core.New(cfg, st, client)}

	start := time.Now()
	p := gatherPrime(context.Background(), app)
	elapsed := time.Since(start)
	if elapsed > 4*time.Second {
		t.Fatalf("gatherPrime took %v on hanging MySelf, want bounded ~2s timeout", elapsed)
	}
	if p.AuthOK || p.AuthErr == "" {
		t.Fatalf("expected AuthOK=false with timeout error, got AuthOK=%v AuthErr=%q", p.AuthOK, p.AuthErr)
	}
}
