package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	apperrors "github.com/kbukum/gokit/errors"
	"github.com/kbukum/gokit/mcp/security"
	"github.com/kbukum/gokit/schema"
	"github.com/kbukum/gokit/tool"
)

const secretCause = "dial tcp 10.0.0.7:5432: password authentication failed"

func TestClientsReceiveOnlyPublicErrorMessages(t *testing.T) {
	t.Parallel()
	causes := map[string]struct {
		err  error
		want string
	}{
		"plain": {err: errors.New(secretCause), want: "tool execution failed"},
		"typed": {err: apperrors.NotFound("order", "42").WithCause(errors.New(secretCause)), want: apperrors.NotFound("order", "42").Message},
	}
	for name, tc := range causes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sink := &auditSink{}
			failing := tool.FromFunc("boom", "Fails", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, tc.err })
			h := newHandler(t, regWith(t, failing.AsCallable()), &security.Policy{Auditor: sink})

			interactive := invokeInteractive(t, h, "chat", nil,
				func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) { return nil, tc.err },
				&sdkmcp.CallToolParamsRaw{Name: "chat"})
			for _, res := range []*sdkmcp.CallToolResult{invoke(t, h, "boom", "boom", json.RawMessage(`{}`)), interactive} {
				if !res.IsError || resultText(res) != tc.want {
					t.Errorf("client text = %q, want %q", resultText(res), tc.want)
				}
			}
			if got := sink.last().Attributes["reason"] + sink.last().Attributes["error"]; !strings.Contains(got, secretCause) {
				t.Errorf("audit lost the cause: %q", got)
			}

			resource := h.wrapResourceHandler("file:///a", func(context.Context, *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
				return nil, tc.err
			})
			if _, err := resource(context.Background(), &sdkmcp.ReadResourceRequest{}); err == nil || strings.Contains(err.Error(), secretCause) {
				t.Errorf("resource error leaks the cause: %v", err)
			}
		})
	}
}

func TestInteractiveArgumentsAreAlwaysValidated(t *testing.T) {
	t.Parallel()
	input := schema.JSON{"type": "object", "properties": map[string]any{"prompt": map[string]any{"type": "string"}}, "required": []any{"prompt"}}
	cases := map[string]*sdkmcp.CallToolParamsRaw{
		"with input responses": {Name: "chat", Arguments: []byte(`{"prompt":7}`), InputResponses: sdkmcp.InputResponseMap{"x": &sdkmcp.ElicitResult{Action: "accept"}}},
		"without arguments":    {Name: "chat"},
	}
	for name, params := range cases {
		h := newHandler(t, nil, &security.Policy{})
		ran := false
		res := invokeInteractive(t, h, "chat", input, func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			ran = true
			return finalResult("done"), nil
		}, params)
		if ran || !res.IsError || !strings.Contains(resultText(res), "validation error") {
			t.Errorf("%s: ran=%t result=%q", name, ran, resultText(res))
		}
	}
}
