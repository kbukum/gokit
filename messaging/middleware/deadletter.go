package middleware

import (
	"context"
	"maps"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kbukum/gokit/messaging"
)

// Headers added to a dead-lettered message.
const (
	HeaderDLQOriginalTopic = "x-dlq-original-topic"
	HeaderDLQError         = "x-dlq-error"
	HeaderDLQTimestamp     = "x-dlq-timestamp"
)

const (
	redactedValue    = "<redacted>"
	maxDLQErrorBytes = 4096
)

// DLQOption configures a DeadLetterProducer.
type DLQOption func(*DeadLetterProducer)

// WithSuffix overrides the default DLQ topic suffix (".dlq").
func WithSuffix(suffix string) DLQOption {
	return func(d *DeadLetterProducer) {
		d.suffix = suffix
	}
}

// DeadLetterProducer sends failed messages to a dead-letter topic.
type DeadLetterProducer struct {
	publisher messaging.Producer
	suffix    string
}

// NewDeadLetterProducer creates a DeadLetterProducer that publishes to "{original_topic}{suffix}" (default suffix is ".dlq").
func NewDeadLetterProducer(publisher messaging.Producer, opts ...DLQOption) *DeadLetterProducer {
	d := &DeadLetterProducer{
		publisher: publisher,
		suffix:    ".dlq",
	}
	for _, opt := range opts {
		opt(d)
	}
	return d
}

// Send forwards the message unchanged (key, payload and headers) to the DLQ topic, so it can be replayed by publishing it
// to the topic in [HeaderDLQOriginalTopic]. It adds the original topic, a sanitized error summary and a UTC timestamp as
// headers. Give the DLQ topic the same access controls as its source: the payload is not redacted.
func (d *DeadLetterProducer) Send(ctx context.Context, msg messaging.Message, originalErr error) error {
	headers := maps.Clone(msg.Headers)
	if headers == nil {
		headers = make(map[string]string, 3)
	}
	headers[HeaderDLQOriginalTopic] = msg.Topic
	headers[HeaderDLQError] = sanitizeSummary(originalErr.Error())
	headers[HeaderDLQTimestamp] = time.Now().UTC().Format(time.RFC3339Nano)

	return d.publisher.Send(ctx, messaging.Message{
		Topic:   msg.Topic + d.suffix,
		Key:     msg.Key,
		Payload: msg.Payload,
		Headers: headers,
	})
}

// sanitizeSummary redacts error text that mentions credentials and bounds the rest.
func sanitizeSummary(value string) string {
	if containsSensitiveMarker(value) {
		return redactedValue
	}
	return truncateStringBytes(value)
}

func truncateStringBytes(value string) string {
	if len(value) <= maxDLQErrorBytes {
		return value
	}
	limit := maxDLQErrorBytes
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	if limit == 0 {
		return "…"
	}
	return value[:limit] + "…"
}

func containsSensitiveMarker(value string) bool {
	lower := strings.ToLower(value)
	for _, part := range []string{"authorization", "cookie", "token", "secret", "password", "credential", "api-key", "apikey"} {
		if strings.Contains(lower, part) {
			return true
		}
	}
	return false
}
