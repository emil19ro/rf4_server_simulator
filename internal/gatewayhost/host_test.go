package gatewayhost

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"

	"rf4server/internal/config"
	"rf4server/internal/gateway"
	"rf4server/internal/logging"
)

func TestConfigureRunsBeforeRealtimeListen(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	realtimeAddr := reserved.Addr().String()
	_ = reserved.Close()

	root := t.TempDir()
	cfg := &config.Config{
		SQLite: config.SQLite{
			Path:       filepath.Join(root, "gateway.db"),
			StaticPath: filepath.Join("..", "..", "server_data", "static.sqlite3"),
		},
		Gateway: config.Gateway{
			LoginAddr:     "127.0.0.1:0",
			RealtimeAddr:  realtimeAddr,
			ObsAddr:       "127.0.0.1:0",
			CertFile:      filepath.Join(root, "cert.pem"),
			KeyFile:       filepath.Join(root, "key.pem"),
			AdvertiseHost: "127.0.0.1",
			LoginDomain:   "localhost",
			MaxConns:      4,
			TokenTTL:      1,
			UseridStart:   1,
			Tunnel:        config.Tunnel{Addr: "127.0.0.1:0", PSK: "test-psk"},
		},
	}
	if err := gateway.EnsureCertForHost(cfg.Gateway.CertFile, cfg.Gateway.KeyFile,
		cfg.Gateway.LoginDomain, cfg.Gateway.AdvertiseHost); err != nil {
		t.Fatal(err)
	}

	stop := errors.New("stop after configure")
	err = Run(t.Context(), cfg, logging.Discard(), Hooks{
		Configure: func(_ context.Context, _ Runtime) (func(), error) {
			probe, err := net.Listen("tcp", realtimeAddr)
			if err != nil {
				t.Fatalf("realtime listener was bound before Configure: %v", err)
			}
			_ = probe.Close()
			return nil, stop
		},
	})
	if !errors.Is(err, stop) {
		t.Fatalf("Run error = %v, want %v", err, stop)
	}
}
