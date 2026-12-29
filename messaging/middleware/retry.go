package middleware

import (
	"context"
	"errors"
	"strconv"

	"github.com/kbukum/gokit/messaging"
	"github.com/kbukum/gokit/resilience"
)

// RetryMiddlewareConfig extends resilience.RetryConfig with a callback invoked when all retry attempts are exhausted (e.g. for DLQ routing).
type RetryMiddlewareConfig struct {
	resilience.RetryConfig

	// OnExhausted is called after all retries fail. When nil, the final handler error is returned.
	// When non-nil, its return value is returned,
	// allowing successful DLQ routing to acknowledge the failed message.
	OnExhausted func(ctx context.Context, msg messaging.Message, err error) error
}

// RetryHandler wraps a MessageHandler with retry logic powered by resilience.RetryFunc. Each retry attempt updates the "x-retry-count" header on the message so downstream consumers (and DLQ producers) can observe how many times processing was attempted. An error wrapping [messaging.ErrTerminal] is not retried and goes straight to OnExhausted.
func RetryHandler(handler messaging.MessageHandler, cfg RetryMiddlewareConfig) messaging.MessageHandler {
	return func(ctx context.Context, msg messaging.Message) error {
		// Clone headers so retries don't mutate the caller's map.
		headers := make(map[string]string, len(msg.Headers)+1)
		for k, v := range msg.Headers {
			headers[k] = v
		}
		msg.Headers = headers

		retry := cfg.RetryConfig
		retryIf := retry.RetryIf
		if retryIf == nil {
			retryIf = resilience.DefaultRetryIf
		}
		retry.RetryIf = func(err error) bool { return !errors.Is(err, messaging.ErrTerminal) && retryIf(err) }
		var attempt int
		err := resilience.RetryFunc(ctx, retry, func() error {
			attempt++
			if attempt > 1 {
				msg.Headers["x-retry-count"] = strconv.Itoa(attempt - 1)
			}
			return handler(ctx, msg)
		})

		if err == nil {
			return nil
		}
		// A canceled delivery is redelivered, not treated as exhausted: shutdown must not dead-letter messages.
		if cfg.OnExhausted == nil || ctx.Err() != nil {
			return err
		}
		return cfg.OnExhausted(ctx, msg, err)
	}
}
