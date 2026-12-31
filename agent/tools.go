package agent

import (
	"context"
	"fmt"
	"sync"

	"github.com/kbukum/gokit/ai"
	"github.com/kbukum/gokit/ai/chat"
	"github.com/kbukum/gokit/tool"
)

func (a *Agent) executeTool(ctx context.Context, tc ai.ToolUseBlock, emit emitFunc) (*tool.Result, error) {
	if a.config.Tools == nil {
		return nil, fmt.Errorf("tool %q not found: no tool registry", tc.Name)
	}
	input := ai.NormalizeToolInput(tc.Input)
	if hookErr := a.emitHookErr(ctx, ToolCallEvent{ToolUseID: tc.ID, Name: tc.Name, Input: input}); hookErr != nil {
		return nil, hookErr
	}
	_ = emit(ToolExecuting{ToolUseID: tc.ID, Name: tc.Name, Input: input})
	toolCtx := tool.NewContext(ctx)
	toolCtx.ToolUseID = tc.ID
	result, err := a.config.Tools.Call(toolCtx, tc.Name, input,
		tool.WithFallbackPolicy(a.config.Policy),
		tool.WithAttemptTimeout(a.config.ToolTimeout),
	)
	if err == nil && result != nil && a.config.ToolFormatter != nil {
		if formatted, fmtErr := a.config.ToolFormatter.Format(tc.Name, result); fmtErr == nil {
			result.Content = formatted
		}
	}
	_ = a.emitHookErr(ctx, ToolResultEvent{ToolUseID: tc.ID, Name: tc.Name, Input: input, Result: result, Err: err})
	_ = emit(ToolComplete{ToolUseID: tc.ID, Name: tc.Name, Result: result, Err: err})
	return result, err
}

func (a *Agent) executeTools(ctx context.Context, calls []ai.ToolUseBlock, emit emitFunc) []chat.ToolResultMessage {
	results := make([]chat.ToolResultMessage, len(calls))
	sem := make(chan struct{}, a.config.ToolConcurrency)
	var wg sync.WaitGroup
	for i, tc := range calls {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, tc ai.ToolUseBlock) {
			defer wg.Done()
			defer func() { <-sem }()
			r, err := a.executeTool(ctx, tc, emit)
			blk := tool.ResultBlock(tc.ID, r, err)
			results[idx] = chat.ToolResultMsg(blk.ID, blk.Content, blk.IsError)
		}(i, tc)
	}
	wg.Wait()
	return results
}
