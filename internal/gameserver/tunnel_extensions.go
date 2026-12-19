package gameserver

import (
	"context"
	"encoding/json"

	"rf4server/internal/tunnel"
)

// RPCExecutor handles an extension request received over the authenticated
// gateway tunnel. Core does not interpret method names or payloads.
type RPCExecutor interface {
	ExecuteRPC(context.Context, tunnel.RPCRequest) (json.RawMessage, error)
}

// SetRPCExecutor installs the optional tunnel RPC handler before Serve.
func (s *Server) SetRPCExecutor(executor RPCExecutor) {
	s.tunnelExtMu.Lock()
	s.rpcExecutor = executor
	s.tunnelExtMu.Unlock()
}
