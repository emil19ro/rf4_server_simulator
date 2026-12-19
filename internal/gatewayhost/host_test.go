package gatewayhost

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"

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

func TestRuntimeReadyClosesAfterGatewayStarts(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{
		SQLite: config.SQLite{
			Path:       filepath.Join(root, "gateway.db"),
			StaticPath: filepath.Join("..", "..", "server_data", "static.sqlite3"),
		},
		Gateway: config.Gateway{
			LoginAddr:     "127.0.0.1:0",
			RealtimeAddr:  "127.0.0.1:0",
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

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan struct{})
	afterReady := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cfg, logging.Discard(), Hooks{
			Configure: func(hookCtx context.Context, runtime Runtime) (func(), error) {
				if runtime.Ready == nil {
					return nil, errors.New("Configure did not receive a ready signal")
				}
				go func() {
					select {
					case <-runtime.Ready:
						close(ready)
					case <-hookCtx.Done():
					}
				}()
				return nil, nil
			},
			AfterReady: func(_ context.Context, runtime Runtime) error {
				select {
				case <-runtime.Ready:
					return errors.New("ready closed before AfterReady")
				default:
				}
				close(afterReady)
				return nil
			},
		})
	}()
	select {
	case <-afterReady:
	case <-time.After(5 * time.Second):
		t.Fatal("gateway did not run AfterReady")
	}
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("gateway did not publish ready")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("gateway did not stop")
	}
}
