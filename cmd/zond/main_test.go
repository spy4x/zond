package main

import (
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spy4x/zond/internal/config"
	"github.com/spy4x/zond/internal/probe"
)

func TestHealthcheckProbesYAMLPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	port := ln.Addr().(*net.TCPAddr).Port

	path := filepath.Join(t.TempDir(), "zond.yml")
	body := "port: " + strconv.Itoa(port) + "\ntargets:\n  - name: x\n    url: http://x\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Setenv("ZOND_TARGETS", "")
	t.Setenv("ZOND_PORT", "")
	t.Setenv("ZOND_CONFIG_PATH", path)

	if code := runHealthcheck(slog.New(slog.NewTextHandler(io.Discard, nil))); code != 0 {
		t.Fatalf("runHealthcheck = %d, want 0 for listener on YAML port %d", code, port)
	}
}

// The image must not pin ZOND_PORT, or it silently overrides `port:` in zond.yml.
func TestDockerfileDoesNotPinPort(t *testing.T) {
	data, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatalf("read Dockerfile: %v", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[0] == "ENV" && strings.HasPrefix(fields[1], "ZOND_PORT") {
			t.Fatalf("Dockerfile sets %q", strings.TrimSpace(line))
		}
	}
}

func TestHTTPServerWriteTimeoutOutlivesSlowTarget(t *testing.T) {
	cfg := &config.Config{
		Port:    8080,
		Targets: []probe.Target{{Name: "slow", URL: "http://x", Timeout: 20 * time.Second}},
	}
	srv := newHTTPServer(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if srv.WriteTimeout <= 20*time.Second {
		t.Fatalf("WriteTimeout = %v, want more than the 20s target timeout", srv.WriteTimeout)
	}
}
