package gateway

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rf4server/internal/config"
)

func TestDockerBridgeLogin(t *testing.T) {
	t.Setenv("RF4_GATEWAY_ADVERTISE_HOST", "127.0.0.1")
	cfg, err := config.Load(filepath.Join("..", "..", "docker", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	if err := os.Mkdir("data", 0700); err != nil {
		t.Fatal(err)
	}
	g := cfg.Gateway
	if err := EnsureCertForHost(g.CertFile, g.KeyFile, g.LoginDomain, g.AdvertiseHost); err != nil {
		t.Fatal(err)
	}
	s, err := NewLoginServer(g, NewMemStore(g.UseridStart), slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "https://api.rf4game.ru/login.php?login=player&password=", nil)
	req.RemoteAddr = "172.19.0.1:34984"
	local := &net.TCPAddr{IP: net.ParseIP("172.19.0.3"), Port: 8443}
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, local))
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<host>127.0.0.1</host><port>9341</port>") {
		t.Errorf("login status %d, realtime host %q; want host-published 127.0.0.1:9341", rec.Code, s.advertiseHostForRequest(req))
	}
	if _, err := os.Stat(filepath.Join("data", "gateway_ip_uids.json")); err != nil {
		t.Errorf("UID mapping missing from player-data: %v", err)
	}
}
