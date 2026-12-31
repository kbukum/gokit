package agent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/kbukum/gokit/ai"
	"github.com/kbukum/gokit/ai/chat"
	"github.com/kbukum/gokit/tool"
)

// historySaveTimeout bounds the history save, which runs even after the run's context ended.
const historySaveTimeout = 10 * time.Second

func (a *Agent) contextTooLarge(msgs []chat.Message) bool {
	budget := a.config.Provider.Capabilities().InputBudget()
	return budget > 0 && a.config.Provider.CountTokens(msgs) > budget
}

func (a *Agent) persistHistory(ctx context.Context, msgs []chat.Message) error {
	if a.config.Store == nil || a.config.SessionID == "" {
		return nil
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), historySaveTimeout)
	defer cancel()
	if err := a.config.Store.Save(saveCtx, a.config.SessionID, msgs); err != nil {
		return fmt.Errorf("agent: save history: %w", err)
	}
	return nil
}

// stopRun saves the history of a run that stops with err and returns its result.
func (a *Agent) stopRun(ctx context.Context, st runState, err error) (*Result, error) {
	if saveErr := a.persistHistory(ctx, st.msgs); saveErr != nil {
		err = errors.Join(err, saveErr)
	}
	return a.resultForError(st, err), err
}

// unexecuted answers the tool calls a stopped run will not execute, so the transcript stays valid.
func unexecuted(calls []ai.ToolUseBlock, cause error) []chat.Message {
	msgs := make([]chat.Message, len(calls))
	for i, call := range calls {
		blk := tool.ResultBlock(call.ID, nil, fmt.Errorf("tool not executed: %w", cause))
		msgs[i] = chat.ToolResultMsg(blk.ID, blk.Content, blk.IsError)
	}
	return msgs
}
