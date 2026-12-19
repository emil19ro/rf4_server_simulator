package gameserver

import (
	"log/slog"
	"runtime/debug"

	"rf4server/internal/tunnel"
)

// RequestDecision describes an optional extension decision made before a
// client request reaches the normal dispatch and receipt path. The zero value
// allows the request. A non-empty Body replaces the request body and is then
// decoded again before dispatch.
type RequestDecision struct {
	Reject bool
	Reason string
	Body   []byte
}

// RequestHook is an optional extension boundary around request dispatch.
// Implementations may inspect the command and decoded body in BeforeRequest,
// and observe successful execution in AfterRequest. Core does not interpret
// command names or extension payloads.
type RequestHook interface {
	BeforeRequest(*Ctx) RequestDecision
	AfterRequest(*Ctx)
}

// SessionInfo is the immutable snapshot exposed to a SessionObserver. Metadata
// and its slices are copied before the callback, so an observer cannot mutate
// the session's OPEN state.
type SessionInfo struct {
	UserID    int64
	SessionID uint64
	Metadata  *tunnel.SessionMetadata
}

// SessionObserver observes the generic gameserver session lifecycle. It is
// called after a session has completed OPEN setup and once when it closes.
type SessionObserver interface {
	OnSessionOpened(SessionInfo)
	OnSessionClosed(SessionInfo)
}

// SetRequestHook installs the optional request boundary. Passing nil restores
// the original core-only dispatch path.
func (s *Server) SetRequestHook(hook RequestHook) {
	s.extMu.Lock()
	s.requestHook = hook
	s.extMu.Unlock()
}

// SetSessionObserver installs the optional session lifecycle observer.
func (s *Server) SetSessionObserver(observer SessionObserver) {
	s.extMu.Lock()
	s.sessionObserver = observer
	s.extMu.Unlock()
}

func (s *Server) requestHookSnapshot() RequestHook {
	s.extMu.RLock()
	hook := s.requestHook
	s.extMu.RUnlock()
	return hook
}

func (s *Server) sessionObserverSnapshot() SessionObserver {
	s.extMu.RLock()
	observer := s.sessionObserver
	s.extMu.RUnlock()
	return observer
}

func (s *Server) beforeRequest(ctx *Ctx) RequestDecision {
	if hook := s.requestHookSnapshot(); hook != nil {
		decision := RequestDecision{}
		func() {
			defer func() {
				if r := recover(); r != nil {
					logExtensionPanic(ctxLog(ctx), "request.BeforeRequest", r)
					decision = RequestDecision{Reject: true, Reason: "扩展请求准入异常"}
				}
			}()
			decision = hook.BeforeRequest(ctx)
		}()
		if decision.Reject && decision.Reason == "" {
			decision.Reason = "请求被扩展拒绝"
		}
		return decision
	}
	return RequestDecision{}
}

func (s *Server) afterRequest(ctx *Ctx, result requestExecutionResult) {
	if result.failed {
		return
	}
	if hook := s.requestHookSnapshot(); hook != nil {
		defer func() {
			if r := recover(); r != nil {
				logExtensionPanic(ctxLog(ctx), "request.AfterRequest", r)
			}
		}()
		hook.AfterRequest(ctx)
	}
}

func ctxLog(ctx *Ctx) *slog.Logger {
	if ctx != nil && ctx.Log != nil {
		return ctx.Log
	}
	return nil
}

func logExtensionPanic(log *slog.Logger, stage string, recovered any) {
	if log == nil {
		return
	}
	log.Error("扩展 hook panic，已隔离", "stage", stage, "panic", recovered, "stack", string(debug.Stack()))
}

func cloneSessionMetadata(metadata *tunnel.SessionMetadata) *tunnel.SessionMetadata {
	if metadata == nil {
		return nil
	}
	clone := *metadata
	clone.ModIDs = append([]string(nil), metadata.ModIDs...)
	clone.Capabilities = append([]string(nil), metadata.Capabilities...)
	return &clone
}

func sessionInfo(sess *Session) SessionInfo {
	if sess == nil {
		return SessionInfo{}
	}
	return SessionInfo{
		UserID:    sess.Userid,
		SessionID: sess.ID,
		Metadata:  cloneSessionMetadata(sess.Metadata),
	}
}

func (s *Server) notifySessionOpened(sess *Session) {
	if observer := s.sessionObserverSnapshot(); observer != nil {
		defer func() {
			if r := recover(); r != nil {
				logExtensionPanic(s.log, "session.OnSessionOpened", r)
			}
		}()
		observer.OnSessionOpened(sessionInfo(sess))
	}
}

func (s *Server) notifySessionClosed(sess *Session) {
	if observer := s.sessionObserverSnapshot(); observer != nil {
		defer func() {
			if r := recover(); r != nil {
				logExtensionPanic(s.log, "session.OnSessionClosed", r)
			}
		}()
		observer.OnSessionClosed(sessionInfo(sess))
	}
}
