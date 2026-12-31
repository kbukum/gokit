package memory

import "github.com/kbukum/gokit/ai/chat"

// tail returns the last n messages, extended back so no tool result is separated from the call it answers.
func tail(msgs []chat.Message, n int) []chat.Message {
	start := max(len(msgs)-n, 0)
	for start > 0 && start < len(msgs) && isToolResult(msgs[start]) {
		start--
	}
	return msgs[start:]
}

// dropOldest removes the first message and the tool results answering it.
func dropOldest(msgs []chat.Message) []chat.Message {
	i := min(1, len(msgs))
	for i < len(msgs) && isToolResult(msgs[i]) {
		i++
	}
	return msgs[i:]
}

func isToolResult(m chat.Message) bool {
	_, ok := m.(chat.ToolResultMessage)
	return ok
}
