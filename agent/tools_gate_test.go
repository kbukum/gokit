package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/kbukum/gokit/agent"
	"github.com/kbukum/gokit/ai"
	"github.com/kbukum/gokit/ai/chat"
	"github.com/kbukum/gokit/llm"
	"github.com/kbukum/gokit/resilience"
	"github.com/kbukum/gokit/tool"
)

type gateInput struct {
	Path string `json:"path"`
}

func gateRegistry(t *testing.T, envelope tool.Envelope, calls *int) *tool.Registry {
	t.Helper()
	tl := tool.FromFunc("gated", "gated tool", func(context.Context, gateInput) (string, error) {
		*calls++
		return "ran", nil
	})
	tl.Def.Envelope = envelope
	reg := tool.NewRegistry()
	if err := reg.Register(tl.AsCallable()); err != nil {
		t.Fatal(err)
	}
	return reg
}

func gateCall(input string) llm.CompletionResponse {
	return llm.CompletionResponse{Message: chat.AssistantMessage{ToolCalls: []ai.ToolUseBlock{{ID: "call_1", Name: "gated", Input: json.RawMessage(input)}}}, StopReason: chat.FinishReasonToolUse}
}

func toolResult(t *testing.T, msgs []chat.Message) chat.ToolResultMessage {
	t.Helper()
	for _, m := range msgs {
		if r, ok := m.(chat.ToolResultMessage); ok {
			return r
		}
	}
	t.Fatal("no tool result")
	return chat.ToolResultMessage{}
}

func TestAgentToolGatesDenyByDefault(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		envelope tool.Envelope
		input    string
	}{
		"destructive":    {envelope: tool.Envelope{Safety: tool.SafetyDestructive}, input: `{"path":"a"}`},
		"sensitive":      {envelope: tool.Envelope{SensitiveInvocations: []tool.SensitivePredicate{{JSONPath: "$.path", Matcher: tool.MatcherExists}}}, input: `{"path":"a"}`},
		"invalid schema": {input: `{"path":42}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			p := newMockProvider(gateCall(tc.input), textResponse("done"))
			r, err := agent.New(agent.Config{Provider: p, Tools: gateRegistry(t, tc.envelope, &calls)}).Run(context.Background(), []chat.Message{chat.User("go")})
			if err != nil {
				t.Fatal(err)
			}
			if calls != 0 {
				t.Fatalf("handler ran %d times, want 0", calls)
			}
			if res := toolResult(t, r.Messages); !res.IsError {
				t.Fatalf("tool result = %#v, want error", res)
			}
		})
	}
}

type denyAll struct{ calls int }

func (d *denyAll) Authorize(context.Context, tool.ToolCall) (allowed bool, reason string, err error) {
	d.calls++
	return false, "no grant", nil
}

func TestAgentToolAuthorizationIsNotRetried(t *testing.T) {
	t.Parallel()
	calls := 0
	authz := &denyAll{}
	reg := gateRegistry(t, tool.Envelope{}, &calls).WithAuthorizer(authz)
	policy := resilience.NewPolicy().WithRetry(resilience.RetryConfig{MaxAttempts: 3, InitialBackoff: time.Millisecond, MaxBackoff: time.Millisecond})
	p := newMockProvider(gateCall(`{"path":"a"}`), textResponse("done"))
	var toolErr error
	ch, err := agent.New(agent.Config{Provider: p, Tools: reg, Policy: policy}).Stream(context.Background(), []chat.Message{chat.User("go")})
	if err != nil {
		t.Fatal(err)
	}
	for evt := range ch {
		if done, ok := evt.(agent.ToolComplete); ok {
			toolErr = done.Err
		}
	}
	if calls != 0 || authz.calls != 1 || !errors.Is(toolErr, tool.ErrToolDenied) {
		t.Fatalf("calls=%d authz=%d err=%v", calls, authz.calls, toolErr)
	}
}
