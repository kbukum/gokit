package httpclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/kbukum/gokit/resilience"
	"github.com/kbukum/gokit/security"
	"github.com/kbukum/gokit/util"
)

// Adapter is a configurable HTTP adapter with built-in auth, TLS, and resilience.
// It can be used as a simple HTTP client
// or as a provider.RequestResponse for composition with the provider framework (WithResilience, Manager, Registry, etc.).
type Adapter struct {
	httpClient  *http.Client
	baseURL     string
	config      Config
	streamClock util.TimerClock
}

// New creates a new HTTP adapter with the given configuration.
func New(cfg Config, opts ...Option) (*Adapter, error) {
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, NewValidationError("default transport must support owned HTTP connection settings")
	}
	transport := base.Clone()

	// Apply TLS configuration
	if cfg.TLS != nil {
		tlsCfg, err := cfg.TLS.Build()
		if err != nil {
			return nil, err
		}
		if tlsCfg != nil {
			transport.TLSClientConfig = tlsCfg
		}
	}

	if cfg.MaxConnsPerHost > 0 {
		transport.MaxConnsPerHost, transport.MaxIdleConnsPerHost = cfg.MaxConnsPerHost, cfg.MaxConnsPerHost
	}

	if cfg.EndpointPolicy != nil {
		transport.Proxy = nil
		transport.DialContext = cfg.EndpointPolicy.DialContext
		transport.DialTLS = nil //nolint:staticcheck // Clear the legacy hook so it cannot bypass validated dialing.
		transport.DialTLSContext = nil
		if cfg.TLS == nil || transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13}
		} else {
			transport.TLSClientConfig.MinVersion = tls.VersionTLS13
		}
	}

	c := &Adapter{
		httpClient: &http.Client{
			Transport:     transport,
			Timeout:       cfg.Timeout,
			CheckRedirect: security.SameOriginRedirect,
		},
		baseURL:     cfg.BaseURL,
		config:      cfg,
		streamClock: util.MonotonicClock{},
	}

	// Config-loaded retry and breaker blocks carry no predicates (functions are not
	// serializable). Default them to the HTTP-aware IsRetryable, so only transient
	// failures are retried or count against the breaker, not a 404 or a bad request.
	// Clone the policy first so defaulting a callback never mutates — or races
	// — a source policy shared across concurrently constructed adapters.
	if p := c.config.ResiliencePolicy; p != nil {
		cloned := p.Clone()
		if cloned.Retry != nil && cloned.Retry.RetryIf == nil {
			cloned.Retry.RetryIf = IsRetryable
		}
		if cloned.CircuitBreaker != nil && cloned.CircuitBreaker.IsFailure == nil {
			cloned.CircuitBreaker.IsFailure = isDependencyFailure
		}
		c.config.ResiliencePolicy = cloned
	}

	// Apply options
	for _, opt := range opts {
		opt(c)
	}
	if cfg.EndpointPolicy != nil {
		c.httpClient.Transport = &endpointTransport{policy: cfg.EndpointPolicy, next: c.httpClient.Transport}
		c.httpClient.CheckRedirect = endpointRedirect(cfg.EndpointRedirects)
	}

	return c, nil
}

// Do executes an HTTP request and returns the complete response. Buffered
// requests run through the configured resilience.Policy — rate limiter, bulkhead,
// circuit breaker, timeout, and retry, in that order — so every configured
// primitive is honored in the policy's documented sequence. Retry applies only to
// idempotent methods, or requests marked Idempotent, whose body can be sent again.
func (c *Adapter) Do(ctx context.Context, req Request) (*Response, error) {
	var retry *resilience.RetryConfig
	if p := c.config.ResiliencePolicy; p != nil && repeatable(req) {
		retry = p.Retry
	}
	return resilience.ExecuteWithRetry(ctx, c.config.ResiliencePolicy, retry, func(callCtx context.Context) (*Response, error) {
		return c.executeRequest(callCtx, req)
	})
}

// repeatable reports whether sending req again is safe and sends the same bytes.
func repeatable(req Request) bool {
	switch req.Method {
	case "", http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodPut, http.MethodDelete:
	default:
		if !req.Idempotent {
			return false
		}
	}
	switch body := req.Body.(type) {
	case *MultipartBody:
		return !slices.ContainsFunc(body.Files, func(f FileField) bool { return f.Data == nil && f.Reader != nil })
	case io.Reader:
		// A consumed reader would resend an empty or partial body.
		return false
	default:
		return true
	}
}

// isDependencyFailure counts transport errors, timeouts, 429 and 5xx against the breaker; other statuses are the caller's fault.
func isDependencyFailure(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Retryable || e.Code == ErrCodeTimeout || e.Code == ErrCodeConnection || e.StatusCode >= http.StatusInternalServerError
	}
	return resilience.DefaultIsFailure(err)
}

// DoStream executes an HTTP request and returns a streaming response.
// The caller must close the returned StreamResponse when done. Note:
// Retry is not applied to streaming requests.
func (c *Adapter) DoStream(ctx context.Context, req Request) (*StreamResponse, error) {
	return c.doStream(ctx, req)
}

// Unwrap returns the underlying *http.Client for advanced use cases.
func (c *Adapter) Unwrap() *http.Client {
	return c.httpClient
}

// executeRequest builds and sends the HTTP request.
func (c *Adapter) executeRequest(ctx context.Context, req Request) (*Response, error) {
	httpReq, err := c.buildRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return nil, NewTimeoutError(redactURLError(err))
		}
		return nil, connectionError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	// Read one byte past the cap so an oversized body is rejected explicitly
	// rather than silently truncated to a shorter, possibly still-decodable one.
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.config.MaxResponseBodyBytes+1))
	if err != nil {
		return nil, NewConnectionError(fmt.Errorf("read response body: %w", err))
	}
	if int64(len(body)) > c.config.MaxResponseBodyBytes {
		return nil, NewResponseTooLargeError(c.config.MaxResponseBodyBytes)
	}

	result := &Response{
		StatusCode: resp.StatusCode,
		Headers:    flattenHeaders(resp.Header),
		Body:       body,
	}

	if classErr := ClassifyStatusCode(resp.StatusCode, body); classErr != nil {
		return result, classErr
	}

	return result, nil
}

// connectionError classifies a failed round trip with query values redacted. A refused redirect is permanent, so it is never retried.
func connectionError(err error) *Error {
	connErr := NewConnectionError(redactURLError(err))
	if errors.Is(err, security.ErrCrossOriginRedirect) {
		connErr.Retryable = false
	}
	return connErr
}

// buildRequest constructs an *http.Request from the adapter config and request.
func (c *Adapter) buildRequest(ctx context.Context, req Request) (*http.Request, error) {
	// Resolve URL
	url := req.Path
	if c.baseURL != "" && !strings.HasPrefix(req.Path, "http://") && !strings.HasPrefix(req.Path, "https://") {
		url = strings.TrimRight(c.baseURL, "/") + "/" + strings.TrimLeft(req.Path, "/")
	}

	if c.config.EndpointPolicy != nil {
		normalized, err := c.config.EndpointPolicy.Normalize(url)
		if err != nil {
			return nil, err
		}
		url = normalized
	}

	// Build body
	body, contentType, err := encodeBody(req.Body)
	if err != nil {
		return nil, NewValidationError(fmt.Sprintf("encode body: %v", err))
	}

	httpReq, err := http.NewRequestWithContext(ctx, req.Method, url, body)
	if err != nil {
		return nil, NewValidationError(fmt.Sprintf("create request: %v", err))
	}

	// Apply query parameters
	if len(req.Query) > 0 {
		q := httpReq.URL.Query()
		for k, v := range req.Query {
			q.Set(k, v)
		}
		httpReq.URL.RawQuery = q.Encode()
	}

	// Apply default headers
	for k, v := range c.config.DefaultHeaders {
		httpReq.Header.Set(k, v)
	}

	// Apply request-specific headers (override defaults)
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	// Set content-type if body present and not already set
	if body != nil && httpReq.Header.Get("Content-Type") == "" && contentType != "" {
		httpReq.Header.Set("Content-Type", contentType)
	}

	// Apply auth: request-level overrides client-level
	auth := c.config.Auth
	if req.Auth != nil {
		auth = req.Auth
	}
	auth.apply(httpReq)

	if c.config.EndpointPolicy != nil {
		return checkedEndpointRequest(c.config.EndpointPolicy, httpReq)
	}
	return httpReq, nil
}

// encodeBody converts a body value into an io.Reader and content type.
func encodeBody(body any) (io.Reader, string, error) {
	if body == nil {
		return nil, "", nil
	}
	switch v := body.(type) {
	case *MultipartBody:
		return v.encode()
	case io.Reader:
		return v, "", nil
	case []byte:
		return bytes.NewReader(v), "", nil
	case string:
		return strings.NewReader(v), "text/plain", nil
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return nil, "", err
		}
		return bytes.NewReader(data), "application/json", nil
	}
}

// flattenHeaders converts multi-value headers to single-value.
func flattenHeaders(h http.Header) map[string]string {
	result := make(map[string]string, len(h))
	for k, v := range h {
		if len(v) > 0 {
			result[k] = v[0]
		}
	}
	return result
}

// --- provider.Provider interface ---

// Name returns the adapter name (implements provider.Provider).
func (c *Adapter) Name() string {
	return c.config.Name
}

// IsAvailable checks if the adapter is ready to handle requests (implements provider.Provider).
func (c *Adapter) IsAvailable(_ context.Context) bool {
	return c.config.ResiliencePolicy.IsAvailable()
}

// --- provider.RequestResponse[Request, *Response] interface ---

// Execute sends an HTTP request and returns the response (implements provider.RequestResponse).
// This is equivalent to Do() but satisfies the provider interface for composition.
func (c *Adapter) Execute(ctx context.Context, req Request) (*Response, error) {
	return c.Do(ctx, req)
}

// --- provider.Closeable interface ---

// Close releases resources held by the adapter (implements provider.Closeable).
func (c *Adapter) Close(_ context.Context) error {
	c.httpClient.CloseIdleConnections()
	return nil
}

// --- Accessor for derivations ---

// GetConfig returns the adapter's configuration.
func (c *Adapter) GetConfig() Config {
	return c.config
}
