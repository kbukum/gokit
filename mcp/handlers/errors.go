package handlers

import (
	"context"
	"errors"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"

	apperrors "github.com/kbukum/gokit/errors"
)

// Option configures a Handler.
type Option func(*Handler)

// WithLogger records the causes of failed handler calls, which clients never receive.
func WithLogger(logger *slog.Logger) Option {
	return func(h *Handler) { h.logger = logger }
}

func (h *Handler) logFailure(ctx context.Context, kind, target string, err error) {
	if h.logger != nil {
		h.logger.ErrorContext(ctx, "MCP handler failed", "kind", kind, "target", target, "error", err)
	}
}

// publicMessage returns the client-safe text for err: a typed error's message, never its cause.
func publicMessage(err error, fallback string) string {
	if appErr, ok := apperrors.AsAppError(err); ok && appErr != nil && appErr.Message != "" {
		return appErr.Message
	}
	return fallback
}

// publicError keeps protocol errors, whose code and message are meant for the client, and reduces any other error to its public message.
func publicError(err error, fallback string) error {
	var wire *jsonrpc.Error
	if errors.As(err, &wire) {
		return wire
	}
	return errors.New(publicMessage(err, fallback))
}
