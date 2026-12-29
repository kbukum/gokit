package memory_test

import (
	"context"
	"testing"

	"github.com/kbukum/gokit/agent/memory"
	"github.com/kbukum/gokit/ai"
	"github.com/kbukum/gokit/ai/chat"
	"github.com/kbukum/gokit/llm"
	llmtestutil "github.com/kbukum/gokit/llm/testutil"
)

// toolExchange is a system prompt, a question, a call with two results and the answer.
func toolExchange() []chat.Message {
	return []chat.Message{
		chat.System("sys"),
		chat.User("question"),
		chat.AssistantMessage{ToolCalls: []ai.ToolUseBlock{{ID: "a", Name: "x"}, {ID: "b", Name: "x"}}},
		chat.ToolResultMsg("a", "1", false),
		chat.ToolResultMsg("b", "2", false),
		chat.Assistant("answer"),
	}
}

func requireNoOrphanResults(t *testing.T, msgs []chat.Message) {
	t.Helper()
	calls := map[string]bool{}
	for _, m := range msgs {
		switch msg := m.(type) {
		case chat.AssistantMessage:
			for _, call := range msg.ToolCalls {
				calls[call.ID] = true
			}
		case chat.ToolResultMessage:
			if !calls[msg.ToolUseID] {
				t.Fatalf("tool result %q without its call in %+v", msg.ToolUseID, msgs)
			}
		}
	}
}

func TestCompactionNeverSplitsToolExchanges(t *testing.T) {
	summarizer := llmtestutil.NewFakeProvider(llmtestutil.WithResponder(
		func(context.Context, llm.CompletionRequest) (llm.CompletionResponse, error) {
			return llmtestutil.TextResponse("summary"), nil
		},
	))
	count := func(msgs []chat.Message) int { return len(msgs) }
	for name, compact := range map[string]func([]chat.Message) ([]chat.Message, error){
		"ring buffer": func(m []chat.Message) ([]chat.Message, error) {
			return memory.RingBuffer{KeepLast: 2}.Compact(context.Background(), m, 0)
		},
		"truncate": func(m []chat.Message) ([]chat.Message, error) {
			return memory.Truncate{KeepLast: 2}.Compact(context.Background(), m, 0)
		},
		"sliding window": func(m []chat.Message) ([]chat.Message, error) {
			return memory.SlidingWindow{TokenCounter: count}.Compact(context.Background(), m, 3)
		},
		"summarize": func(m []chat.Message) ([]chat.Message, error) {
			return memory.Summarize{Provider: summarizer, KeepLast: 2}.Compact(context.Background(), m, 0)
		},
		"window store": func(m []chat.Message) ([]chat.Message, error) {
			store := memory.NewSlidingWindowStore(memory.NewMapStore(), 2)
			if err := store.Save(context.Background(), "s", m); err != nil {
				return nil, err
			}
			return store.Load(context.Background(), "s")
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := compact(toolExchange())
			if err != nil {
				t.Fatal(err)
			}
			requireNoOrphanResults(t, got)
			last, ok := got[len(got)-1].(chat.AssistantMessage)
			if !ok || last.Text() != "answer" {
				t.Fatalf("kept %+v, want the latest answer", got)
			}
		})
	}

	// When the newest exchange alone exceeds the budget it stays whole.
	msgs := toolExchange()[:5]
	got, err := memory.SlidingWindow{TokenCounter: count}.Compact(context.Background(), msgs, 1)
	if err != nil {
		t.Fatal(err)
	}
	requireNoOrphanResults(t, got)
	if len(got) != 4 {
		t.Fatalf("kept %d messages, want system, call and both results", len(got))
	}
}
