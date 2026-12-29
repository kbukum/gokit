package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/kbukum/gokit/httpclient"
)

// Sentinel errors.
var (
	ErrNoDialect    = errors.New("llm: dialect is required")
	ErrNoSSEReader  = errors.New("llm: expected SSE stream but got no SSE reader")
	ErrNoStreamBody = errors.New("llm: expected stream body but got nil")
)

// Adapter is a config-driven LLM client that works with any provider via the Dialect pattern.
//
// It composes gokit's HTTP adapter with a Dialect that handles provider-specific request/response mapping.
// This gives you:
//   - TLS, auth, resilience, timeout and typed JSON calls from the HTTP adapter
//   - Provider-specific mapping from the Dialect
//
// Adapter implements:
//   - provider.RequestResponse[CompletionRequest, CompletionResponse]
//   - provider.Streamable[CompletionRequest, CompletionResponse, StreamEvent]
//   - provider.Closeable
type Adapter struct {
	http         *httpclient.Adapter
	dialect      Dialect
	model        string
	temp         float64
	maxTokens    int
	streamLimits StreamLimits
}

// New creates an LLM adapter from config using the supplied dialect registry.
// The config's Dialect field must match a name registered in `registry`.
// Pass an explicit registry built via [NewDialectRegistry]
// and populated via the driver packages' Register functions.
func New(registry *DialectRegistry, cfg Config) (*Adapter, error) {
	if registry == nil {
		return nil, fmt.Errorf("llm: dialect registry is nil")
	}
	cfg.applyDefaults()

	dialect, err := registry.Get(cfg.Dialect)
	if err != nil {
		return nil, err
	}

	return newAdapter(dialect, cfg)
}

// NewWithDialect creates an LLM adapter with an explicit dialect instance.
// Use this when you don't want to rely on the global dialect registry.
func NewWithDialect(dialect Dialect, cfg Config) (*Adapter, error) {
	if dialect == nil {
		return nil, ErrNoDialect
	}
	cfg.applyDefaults()
	if cfg.Name == "" {
		cfg.Name = dialect.Name() + "-llm"
	}
	return newAdapter(dialect, cfg)
}

func newAdapter(dialect Dialect, cfg Config) (*Adapter, error) {
	if err := cfg.StreamLimits.validate(); err != nil {
		return nil, err
	}
	httpCfg := httpclient.Config{
		BaseURL:        cfg.BaseURL,
		Name:           cfg.Name,
		Timeout:        cfg.Timeout,
		Auth:           cfg.Auth,
		TLS:            cfg.TLS,
		DefaultHeaders: jsonHeaders(cfg.Headers),
		Stream:         cfg.Stream,
		EndpointPolicy: cfg.EndpointPolicy,
	}
	if cfg.ResiliencePolicy != nil {
		httpCfg.ResiliencePolicy = cfg.ResiliencePolicy
	}
	client, err := httpclient.New(httpCfg)
	if err != nil {
		return nil, fmt.Errorf("llm: create http client: %w", err)
	}

	return &Adapter{
		http:         client,
		dialect:      dialect,
		model:        cfg.Model,
		temp:         cfg.Temperature,
		maxTokens:    cfg.MaxTokens,
		streamLimits: cfg.StreamLimits,
	}, nil
}

// jsonHeaders returns a copy of headers with JSON Content-Type and Accept defaults.
func jsonHeaders(headers map[string]string) map[string]string {
	out := map[string]string{"Content-Type": "application/json", "Accept": "application/json"}
	for k, v := range headers {
		delete(out, http.CanonicalHeaderKey(k))
		out[k] = v
	}
	return out
}

// --- provider.Provider interface ---

// Name returns the adapter name.
func (a *Adapter) Name() string { return a.http.Name() }

// IsAvailable checks if the LLM provider is reachable.
// Uses the dialect's health endpoint if available, otherwise delegates to the HTTP adapter.
func (a *Adapter) IsAvailable(ctx context.Context) bool {
	if hp := a.dialect.HealthPath(); hp != "" {
		_, err := httpclient.Get[json.RawMessage](ctx, a.http, hp)
		return err == nil
	}
	return a.http.IsAvailable(ctx)
}

// --- provider.Closeable interface ---

// Close releases resources.
func (a *Adapter) Close(ctx context.Context) error { return a.http.Close(ctx) }

// --- provider.RequestResponse[CompletionRequest, CompletionResponse] interface ---

// Execute sends a completion request and returns the full response.
func (a *Adapter) Execute(ctx context.Context, req CompletionRequest) (CompletionResponse, error) {
	a.applyDefaults(&req)

	body, err := a.dialect.BuildRequest(req)
	if err != nil {
		return CompletionResponse{}, fmt.Errorf("llm: build request: %w", err)
	}

	resp, err := httpclient.Post[json.RawMessage](ctx, a.http, a.dialect.ChatPath(), body, httpclient.WithIdempotent())
	if err != nil {
		return CompletionResponse{}, fmt.Errorf("llm: execute: %w", err)
	}

	result, err := a.dialect.ParseResponse(resp.Data)
	if err != nil {
		return CompletionResponse{}, fmt.Errorf("llm: parse response: %w", err)
	}
	return *result, nil
}

// --- provider.Streamable streaming ---

// Stream sends a completion request and returns canonical stream events.
// The channel is closed when the stream ends or an error occurs.
func (a *Adapter) Stream(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error) {
	return a.stream(ctx, req, nil)
}

func (a *Adapter) stream(ctx context.Context, req CompletionRequest, finished func(error)) (<-chan StreamEvent, error) {
	// Keep final event delivery bounded even after HTTP completion cancels its transport context.
	ctx, cancel := context.WithTimeout(ctx, a.http.GetConfig().Stream.TotalTimeout)
	a.applyDefaults(&req)
	req.Stream = true

	body, err := a.dialect.BuildRequest(req)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("llm: build stream request: %w", err)
	}

	streamResp, err := a.http.DoStream(ctx, httpclient.Request{
		Method:                  http.MethodPost,
		Path:                    a.dialect.ChatPath(),
		Body:                    body,
		RequireStreamCompletion: true,
	})
	if err != nil {
		cancel()
		return nil, fmt.Errorf("llm: stream: %w", err)
	}

	ch := make(chan StreamEvent, 1)
	go func() {
		defer cancel()
		a.runStream(ctx, streamResp, req.Model, ch, finished)
	}()
	return ch, nil
}

// --- Accessors ---

// Dialect returns the dialect used by this adapter.
func (a *Adapter) Dialect() Dialect { return a.dialect }

// HTTP returns the underlying HTTP adapter for advanced use cases.
func (a *Adapter) HTTP() *httpclient.Adapter { return a.http }

// --- internal ---

func (a *Adapter) applyDefaults(req *CompletionRequest) {
	if req.Model == "" {
		req.Model = a.model
	}
	if req.Temperature == nil && a.temp != 0 {
		req.Temperature = &a.temp
	}
	if req.MaxTokens == 0 {
		req.MaxTokens = a.maxTokens
	}
}
