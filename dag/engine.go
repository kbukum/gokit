package dag

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/kbukum/gokit/dag/status"
)

// Engine executes a graph in dependency order.
type Engine struct {
	// MaxParallel limits concurrent nodes per level (0 = unlimited).
	MaxParallel int
	// Config applies engine-wide failure behavior. Nil preserves legacy skip-dependent behavior.
	Config *EngineConfig
}

// ExecuteBatch runs ALL nodes in dependency order, one-shot.
func (e *Engine) ExecuteBatch(ctx context.Context, g *Graph, state *State) (*Result, error) {
	return e.execute(ctx, g, state, nil)
}

// ExecuteStreaming runs only nodes that pass the filter.
// Nodes that don't pass are marked as "skipped".
func (e *Engine) ExecuteStreaming(ctx context.Context, g *Graph, state *State, filter NodeFilter) (*Result, error) {
	return e.execute(ctx, g, state, filter)
}

// NodeFilter returns true if a node should execute in this cycle.
type NodeFilter func(nodeName string, state *State) bool

// run holds the graph-execution state threaded through a single ExecuteBatch/ExecuteStreaming call.
type run struct {
	g         *Graph
	state     *State
	result    *Result
	upstreams map[string][]string
}

func (e *Engine) execute(ctx context.Context, g *Graph, state *State, filter NodeFilter) (*Result, error) {
	start := time.Now()

	levels, err := BuildLevels(g)
	if err != nil {
		return nil, err
	}

	// Build upstream dependency map: node → list of nodes it depends on
	upstreams := make(map[string][]string)
	for _, edge := range g.Edges {
		upstreams[edge.To] = append(upstreams[edge.To], edge.From)
	}

	r := &run{
		g:         g,
		state:     state,
		result:    &Result{NodeResults: make(map[string]NodeResult)},
		upstreams: upstreams,
	}

	for _, level := range levels {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		var toRun []string
		for _, name := range level {
			// Check upstream dependency results from this cycle
			if skipStatus, shouldSkip := e.checkUpstreams(r, name); shouldSkip {
				r.result.NodeResults[name] = NodeResult{
					Name:   name,
					Status: skipStatus,
				}
				continue
			}

			// Apply schedule/condition filter
			if filter != nil && !filter(name, state) {
				r.result.NodeResults[name] = NodeResult{
					Name:   name,
					Status: status.Skipped,
				}
				continue
			}
			toRun = append(toRun, name)
		}

		if len(toRun) == 0 {
			continue
		}

		// Execute nodes in this level concurrently
		e.executeLevel(ctx, r, toRun)

		// Check for on_error=fail after each level
		for _, name := range toRun {
			nr, ok := r.result.NodeResults[name]
			if !ok {
				continue
			}
			if nr.Status != status.Failed && nr.Status != status.Unavailable {
				continue
			}
			if e.nodeFailurePolicy(g.GetNodeDef(name)) == FailFast {
				r.result.Duration = time.Since(start)
				return nil, fmt.Errorf("dag: node %q failed with failure_policy=fail_fast: %w", name, nr.Error)
			}
		}
	}

	// A run canceled during its last level is incomplete, not successful.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.result.Duration = time.Since(start)
	return r.result, nil
}

// checkUpstreams examines this cycle's results for all upstream dependencies.
// Returns (skipStatus, true) if the node should be skipped, or ("", false) to proceed.
// For skipped dependencies, also checks if state has cached output from a previous cycle.
func (e *Engine) checkUpstreams(r *run, name string) (status.Status, bool) {
	for _, upstream := range r.upstreams[name] {
		ur, exists := r.result.NodeResults[upstream]
		if !exists {
			continue // upstream not yet processed or not in this cycle
		}

		policy := e.nodeFailurePolicy(r.g.GetNodeDef(upstream))
		if policy != SkipDependents {
			continue
		}

		switch ur.Status {
		case status.Completed:
			// Upstream succeeded; the dependent may proceed.
		case status.Unavailable, status.DepUnavailable:
			return status.DepUnavailable, true
		case status.Failed, status.DepFailed:
			return status.DepFailed, true
		case status.Skipped, status.DepSkipped:
			// Dependency was filtered/skipped this cycle. Only skip the dependent if the dependency never completed in
			// an earlier cycle and its name holds no seeded value.
			if _, seeded := r.state.Get(upstream); !seeded && !r.state.hasCompleted(upstream) {
				return status.DepSkipped, true
			}
		}
	}
	return "", false
}

func (e *Engine) executeLevel(ctx context.Context, r *run, names []string) {
	var mu sync.Mutex
	var wg sync.WaitGroup

	sem := make(chan struct{}, e.concurrency(len(names)))

	for _, name := range names {
		wg.Add(1)
		go func(nodeName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			nr := e.executeNode(ctx, r.g.Nodes[nodeName], r.state)
			if nr.Status == status.Completed {
				r.state.markCompleted(nodeName)
			}
			mu.Lock()
			r.result.NodeResults[nodeName] = nr
			mu.Unlock()
		}(name)
	}

	wg.Wait()
}

func (e *Engine) executeNode(ctx context.Context, node Node, state *State) NodeResult {
	start := time.Now()
	output, err := node.Run(ctx, state)
	duration := time.Since(start)

	if err != nil {
		nodeStatus := status.Failed
		if errors.Is(err, ErrUnavailable) {
			nodeStatus = status.Unavailable
		}
		return NodeResult{
			Name:     node.Name(),
			Status:   nodeStatus,
			Duration: duration,
			Error:    err,
		}
	}

	return NodeResult{
		Name:     node.Name(),
		Status:   status.Completed,
		Duration: duration,
		Output:   output,
	}
}

func (e *Engine) concurrency(levelSize int) int {
	maxParallel := e.MaxParallel
	if maxParallel <= 0 && e != nil && e.Config != nil {
		maxParallel = e.Config.MaxParallel
	}
	if maxParallel <= 0 || maxParallel > levelSize {
		return levelSize
	}
	return maxParallel
}

// AsTool wraps a DAG pipeline execution as a provider.RequestResponse.
// Input is written to state via InputFn, output is read via OutputFn.
func AsTool[I, O any](engine *Engine, graph *Graph, cfg ToolConfig[I, O]) *Tool[I, O] {
	return &Tool[I, O]{
		engine: engine,
		graph:  graph,
		cfg:    cfg,
	}
}

// ToolConfig configures how a DAG pipeline maps to a provider interface.
type ToolConfig[I, O any] struct {
	// Name is the provider name.
	Name string
	// InputFn writes input into state before execution.
	InputFn func(input I, state *State)
	// OutputFn reads output from state after execution.
	OutputFn func(state *State) (O, error)
}

// Tool wraps a DAG pipeline as a provider.RequestResponse.
type Tool[I, O any] struct {
	engine *Engine
	graph  *Graph
	cfg    ToolConfig[I, O]
}

func (t *Tool[I, O]) Name() string                       { return t.cfg.Name }
func (t *Tool[I, O]) IsAvailable(_ context.Context) bool { return true }

// Execute runs the graph once. A node failure is returned unless the node's policy is [Continue]; unavailable nodes
// are tolerated and left to OutputFn.
func (t *Tool[I, O]) Execute(ctx context.Context, input I) (O, error) {
	var zero O
	state := NewState()
	t.cfg.InputFn(input, state)

	result, err := t.engine.ExecuteBatch(ctx, t.graph, state)
	if err != nil {
		return zero, err
	}
	var failures []error
	for _, name := range slices.Sorted(maps.Keys(result.NodeResults)) {
		if nr := result.NodeResults[name]; nr.Status == status.Failed && t.engine.nodeFailurePolicy(t.graph.GetNodeDef(name)) != Continue {
			failures = append(failures, fmt.Errorf("dag: node %q failed: %w", name, nr.Error))
		}
	}
	if len(failures) > 0 {
		return zero, errors.Join(failures...)
	}

	return t.cfg.OutputFn(state)
}
