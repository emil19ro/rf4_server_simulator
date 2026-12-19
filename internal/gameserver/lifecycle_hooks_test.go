package gameserver

import (
	"bytes"
	"sync/atomic"
	"testing"

	"rf4server/internal/config"
	"rf4server/internal/logging"
	"rf4server/internal/tunnel"
)

type lifecycleHookProbe struct {
	before atomic.Int32
	after  atomic.Int32
	bodyOK atomic.Bool
}

func (p *lifecycleHookProbe) BeforeRequest(ctx *Ctx) RequestDecision {
	p.before.Add(1)
	return RequestDecision{Body: emptyArgsBody()}
}

func (p *lifecycleHookProbe) AfterRequest(ctx *Ctx) {
	if bytes.Equal(ctx.Body, emptyArgsBody()) {
		p.bodyOK.Store(true)
	}
	p.after.Add(1)
}

func TestRequestHookRewritesBeforeDispatchAndObservesSuccess(t *testing.T) {
	srv := NewServer(config.Game{Tunnel: config.Tunnel{PSK: "hook-test"}}, logging.Discard(), nil)
	probe := &lifecycleHookProbe{}
	srv.SetRequestHook(probe)
	srv.dispatch.Register(250, 7, func(ctx *Ctx) ([]byte, bool) {
		if !bytes.Equal(ctx.Body, emptyArgsBody()) {
			t.Fatalf("handler body=%x, want rewritten body=%x", ctx.Body, emptyArgsBody())
		}
		return emptyArgsBody(), true
	})
	h := newReceiptTestSession(t, srv, 1, "hook-token")
	h.send(250, 7, 1, []byte{0x01}, 0)
	if got := waitReceiptResponse(t, h); got == nil {
		t.Fatal("missing response")
	}
	if probe.before.Load() != 1 || probe.after.Load() != 1 {
		t.Fatalf("hook calls before=%d after=%d, want 1/1", probe.before.Load(), probe.after.Load())
	}
	if !probe.bodyOK.Load() {
		t.Fatal("after hook did not observe rewritten body")
	}
}

type sessionObserverProbe struct {
	opened SessionInfo
	closed SessionInfo
	openN  atomic.Int32
	closeN atomic.Int32
}

func (p *sessionObserverProbe) OnSessionOpened(info SessionInfo) {
	p.opened = info
	p.openN.Add(1)
}

func (p *sessionObserverProbe) OnSessionClosed(info SessionInfo) {
	p.closed = info
	p.closeN.Add(1)
}

func TestSessionObserverReceivesCopiedMetadata(t *testing.T) {
	srv := NewServer(config.Game{Tunnel: config.Tunnel{PSK: "observer-test"}}, logging.Discard(), nil)
	probe := &sessionObserverProbe{}
	srv.SetSessionObserver(probe)
	sess := newSession(srv, 42, "observer-token", 1000001, nil)
	sess.Metadata = &tunnel.SessionMetadata{
		ContentHash:  "hash-a",
		ModIDs:       []string{"mod-a"},
		Capabilities: []string{"cap-a"},
	}
	srv.notifySessionOpened(sess)
	srv.notifySessionClosed(sess)

	if probe.openN.Load() != 1 || probe.closeN.Load() != 1 {
		t.Fatalf("observer calls opened=%d closed=%d, want 1/1", probe.openN.Load(), probe.closeN.Load())
	}
	sess.Metadata.ModIDs[0] = "changed"
	sess.Metadata.Capabilities[0] = "changed"
	if probe.opened.Metadata == nil || probe.opened.Metadata.ModIDs[0] != "mod-a" || probe.opened.Metadata.Capabilities[0] != "cap-a" {
		t.Fatalf("observer metadata was not copied: %+v", probe.opened.Metadata)
	}
	if probe.closed.Metadata == nil || probe.closed.Metadata.ContentHash != "hash-a" {
		t.Fatalf("closed observer metadata=%+v", probe.closed.Metadata)
	}
}
