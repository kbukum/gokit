package handlers

import (
	"log/slog"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kbukum/gokit/mcp/security"
	"github.com/kbukum/gokit/tool"
)

// Handler wires a tool.Registry and a security.Policy onto an SDK server.
// It carries the shared dependencies for every protocol feature
// so the individual handlers do not thread them through call signatures.
type Handler struct {
	sdk      *sdkmcp.Server
	registry *tool.Registry
	policy   *security.Policy
	prefix   string
	logger   *slog.Logger
}

// New builds a Handler bound to the SDK server, backing registry, hardening policy,
// and exposed-name prefix.
func New(sdk *sdkmcp.Server, registry *tool.Registry, policy *security.Policy, prefix string, opts ...Option) *Handler {
	h := &Handler{sdk: sdk, registry: registry, policy: policy, prefix: prefix}
	for _, opt := range opts {
		opt(h)
	}
	return h
}
