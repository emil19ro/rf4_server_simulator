package gateway

import (
	"log/slog"
	"testing"
	"time"
)

// A reconnect attempt must be owned by the manager lifecycle. Closing the
// gateway during a long backoff must wake the attempt immediately instead of
// leaving a goroutine sleeping until the next retry window.
func TestTunnelManagerCloseCancelsBackoff(t *testing.T) {
	m := NewTunnelManager("127.0.0.1:1", "lifecycle-test-psk", slog.Default(), nil, nil)
	m.mu.Lock()
	m.retryN = 5 // 32 seconds without lifecycle cancellation
	m.mu.Unlock()

	result := make(chan error, 1)
	go func() {
		_, err := m.getConn()
		result <- err
	}()
	time.Sleep(30 * time.Millisecond)

	start := time.Now()
	m.Close()
	select {
	case err := <-result:
		if err != errTunnelClosed {
			t.Fatalf("getConn returned %v after Close, want errTunnelClosed", err)
		}
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("Close did not cancel reconnect backoff promptly: %v", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("getConn remained asleep after TunnelManager.Close")
	}
}
