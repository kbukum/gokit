package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/kbukum/gokit/agent"
	"github.com/kbukum/gokit/agent/memory"
	"github.com/kbukum/gokit/ai"
	"github.com/kbukum/gokit/ai/chat"
	"github.com/kbukum/gokit/llm"
)

type failingSaveStore struct {
	*memory.MapStore
	err error
}

func (s failingSaveStore) Save(context.Context, string, []chat.Message) error { return s.err }

type contextCheckingStore struct{ *memory.MapStore }

func (s contextCheckingStore) Save(ctx context.Context, id string, msgs []chat.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.MapStore.Save(ctx, id, msgs)
}

func requirePairedToolCalls(t *testing.T, msgs []chat.Message) {
	t.Helper()
	pending := map[string]bool{}
	for i, m := range msgs {
		switch msg := m.(type) {
		case chat.AssistantMessage:
			for _, call := range msg.ToolCalls {
				pending[call.ID] = true
			}
		case chat.ToolResultMessage:
			if !pending[msg.ToolUseID] {
				t.Fatalf("message %d answers no call: %+v", i, msg)
			}
			delete(pending, msg.ToolUseID)
		}
	}
	if len(pending) > 0 {
		t.Fatalf("unanswered tool calls %v in %+v", pending, msgs)
	}
}

func twoToolCalls() llm.CompletionResponse {
	calls := []ai.ToolUseBlock{{ID: "call_1", Name: "calculator", Input: json.RawMessage(`{}`)}, {ID: "call_2", Name: "calculator", Input: json.RawMessage(`{}`)}}
	return llm.CompletionResponse{Message: chat.AssistantMessage{ToolCalls: calls}, StopReason: chat.FinishReasonToolUse, Usage: llm.Usage{InputTokens: 20, OutputTokens: 10}}
}

func TestAgentStoppedRunsAnswerEveryToolCall(t *testing.T) {
	for name, limits := range map[string]agent.Config{
		"max tokens":     {MaxTokens: 25},
		"max tool calls": {MaxToolCalls: 1},
	} {
		t.Run(name, func(t *testing.T) {
			store := memory.NewMapStore()
			limits.Provider = newMockProvider(twoToolCalls())
			limits.Tools = makeMockTool("calculator", "42")
			limits.Store, limits.SessionID = store, "s"
			r, err := agent.New(limits).Run(context.Background(), []chat.Message{chat.User("calc")})
			if err == nil {
				t.Fatal("want a limit error")
			}
			requirePairedToolCalls(t, r.Messages)
			saved, loadErr := store.Load(context.Background(), "s")
			if loadErr != nil || len(saved) != 4 {
				t.Fatalf("saved %d messages (%v), want user, assistant and two results", len(saved), loadErr)
			}
		})
	}
}

func TestAgentReportsHistorySaveFailure(t *testing.T) {
	failure := errors.New("disk full")
	for name, cfg := range map[string]agent.Config{
		"completed": {Provider: newMockProvider(textResponse("done"))},
		"limited":   {Provider: newMockProvider(twoToolCalls()), Tools: makeMockTool("calculator", "42"), MaxTokens: 25},
	} {
		t.Run(name, func(t *testing.T) {
			cfg.Store, cfg.SessionID = failingSaveStore{MapStore: memory.NewMapStore(), err: failure}, "s"
			r, err := agent.New(cfg).Run(context.Background(), []chat.Message{chat.User("hi")})
			if !errors.Is(err, failure) || r == nil {
				t.Fatalf("Run = %v, %v, want a result and the save error", r, err)
			}
			if name == "limited" && !errors.Is(err, agent.ErrMaxTokensExceeded) {
				t.Fatalf("err = %v, want the limit error kept", err)
			}
		})
	}
}

func TestAgentSavesHistoryAfterCancellation(t *testing.T) {
	store := contextCheckingStore{memory.NewMapStore()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a := agent.New(agent.Config{Provider: newMockProvider(textResponse("done")), Store: store, SessionID: "s"})
	_, err := a.Run(ctx, []chat.Message{chat.User("hi")})
	if !errors.Is(err, agent.ErrCancelled) {
		t.Fatalf("err = %v, want ErrCancelled", err)
	}
	if saved, loadErr := store.Load(context.Background(), "s"); loadErr != nil || len(saved) != 1 {
		t.Fatalf("saved = %v (%v), want the user message", saved, loadErr)
	}
}
