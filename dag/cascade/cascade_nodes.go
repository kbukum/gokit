package cascade

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kbukum/gokit/dag/status"
	"github.com/kbukum/gokit/provider"
)

// stageOutcome is a stage's merged node results. ok reports whether any node succeeded; err is set when the stage failed.
type stageOutcome[O any] struct {
	result O
	ok     bool
	err    error
}

// nodeSet merges the successful results of a set of nodes and keeps their failures.
type nodeSet[O any] struct {
	result   O
	ok       bool
	failures []error
}

func (s *nodeSet[O]) add(result O, mergeFunc func(O, O) O) {
	if mergeFunc != nil && s.ok {
		s.result = mergeFunc(s.result, result)
	} else {
		s.result = result
	}
	s.ok = true
}

// outcome applies the stage's node failure policy: failures fail the stage unless it continues with partial results
// and at least one node succeeded.
func (s *nodeSet[O]) outcome(policy StageNodeFailurePolicy) stageOutcome[O] {
	if len(s.failures) > 0 && (policy != StageContinueWithPartial || !s.ok) {
		return stageOutcome[O]{err: errors.Join(s.failures...)}
	}
	return stageOutcome[O]{result: s.result, ok: s.ok}
}

type stageExecution[I, O any] struct {
	name   string
	nodes  []*cascadeNode[I, O]
	sb     *StageBuilder[I, O]
	input  I
	traces map[string]CascadeNodeTrace
}

func (e *stageExecution[I, O]) skip(nodes []*cascadeNode[I, O]) {
	for _, node := range nodes {
		e.traces[node.name] = CascadeNodeTrace{Name: node.name, Stage: e.name, Status: status.Skipped, Meta: node.meta}
	}
}

func (e *stageExecution[I, O]) record(node *cascadeNode[I, O], dur time.Duration, err error) {
	nodeStatus := status.Completed
	if err != nil {
		nodeStatus = status.Failed
	}
	e.traces[node.name] = CascadeNodeTrace{Name: node.name, Stage: e.name, Duration: dur, Status: nodeStatus, Meta: node.meta, Error: err}
}

func (c *Cascade[I, O]) buildStage(spec *stageSpec[I, O], input I) *StageBuilder[I, O] {
	sb := &StageBuilder[I, O]{name: spec.name}
	spec.buildFn(sb, input)
	return sb
}

func (c *Cascade[I, O]) executeStage(ctx context.Context, spec *stageSpec[I, O], input I) (outcome stageOutcome[O], traces map[string]CascadeNodeTrace, advanceFn func(O) bool) {
	sb := c.buildStage(spec, input)
	traces = make(map[string]CascadeNodeTrace)

	if len(sb.nodes) == 0 {
		return stageOutcome[O]{}, traces, sb.advanceFn
	}

	stageCtx := ctx
	if sb.timeout > 0 {
		var cancel context.CancelFunc
		stageCtx, cancel = context.WithTimeout(ctx, sb.timeout)
		defer cancel()
	}

	exec := stageExecution[I, O]{
		name:   spec.name,
		nodes:  c.orderStageNodes(sb.nodes),
		sb:     sb,
		input:  input,
		traces: traces,
	}
	if len(sb.edges) == 0 {
		set := c.executeNodes(stageCtx, exec)
		return set.outcome(sb.failurePolicy), traces, sb.advanceFn
	}
	set, err := c.executeNodesWithEdges(stageCtx, exec)
	if err != nil {
		return stageOutcome[O]{err: err}, traces, sb.advanceFn
	}
	return set.outcome(sb.failurePolicy), traces, sb.advanceFn
}

func (c *Cascade[I, O]) orderStageNodes(nodes []*cascadeNode[I, O]) []*cascadeNode[I, O] {
	if c.orderFunc == nil {
		return nodes
	}

	nodeMap := make(map[string]*cascadeNode[I, O], len(nodes))
	for _, n := range nodes {
		nodeMap[n.name] = n
	}

	orderables := make([]orderableNode, len(nodes))
	for i, n := range nodes {
		orderables[i] = orderableNode{Name: n.name, Meta: n.meta}
	}
	orderables = c.orderFunc(orderables)

	// The strategy is user-supplied: ignore unknown or duplicate names, then
	// append any nodes it omitted in their original order so ordering can never
	// drop, duplicate, or introduce nodes.
	ordered := make([]*cascadeNode[I, O], 0, len(nodes))
	seen := make(map[string]bool, len(nodes))
	for _, o := range orderables {
		n, ok := nodeMap[o.Name]
		if !ok || seen[o.Name] {
			continue
		}
		seen[o.Name] = true
		ordered = append(ordered, n)
	}
	for _, n := range nodes {
		if !seen[n.name] {
			ordered = append(ordered, n)
		}
	}
	return ordered
}

// executeNodes runs independent nodes, concurrently up to the cascade's limit.
func (c *Cascade[I, O]) executeNodes(ctx context.Context, exec stageExecution[I, O]) nodeSet[O] {
	type nodeResult struct {
		result O
		err    error
		dur    time.Duration
		meta   provider.Meta
	}

	maxParallel := c.maxParallel
	if maxParallel <= 0 {
		maxParallel = len(exec.nodes)
	}

	if maxParallel == 1 {
		return c.executeNodesSequentially(ctx, exec)
	}

	sem := make(chan struct{}, maxParallel)
	results := make([]nodeResult, len(exec.nodes))
	var wg sync.WaitGroup

	for i, node := range exec.nodes {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			start := time.Now()
			result, err := node.execute(ctx, exec.input)
			results[i] = nodeResult{result: result, err: err, dur: time.Since(start), meta: node.meta}
		})
	}
	wg.Wait()

	var set nodeSet[O]
	for i, r := range results {
		node := exec.nodes[i]
		exec.record(node, r.dur, r.err)
		if r.err != nil {
			set.failures = append(set.failures, fmt.Errorf("node %q: %w", node.name, r.err))
			continue
		}
		set.add(r.result, c.mergeFunc)
	}
	return set
}

// executeNodesSequentially stops after the first failure unless the stage continues with partial results.
func (c *Cascade[I, O]) executeNodesSequentially(ctx context.Context, exec stageExecution[I, O]) nodeSet[O] {
	var set nodeSet[O]
	for i, node := range exec.nodes {
		if err := ctx.Err(); err != nil {
			exec.skip(exec.nodes[i:])
			set.failures = append(set.failures, err)
			break
		}
		if len(set.failures) > 0 && exec.sb.failurePolicy != StageContinueWithPartial {
			exec.skip(exec.nodes[i:])
			break
		}

		start := time.Now()
		result, err := node.execute(ctx, exec.input)
		exec.record(node, time.Since(start), err)
		if err != nil {
			set.failures = append(set.failures, fmt.Errorf("node %q: %w", node.name, err))
			continue
		}
		set.add(result, c.mergeFunc)
	}
	return set
}

// executeNodesWithEdges runs nodes level by level. Unless the stage continues with partial results, a failed level
// stops the levels after it.
func (c *Cascade[I, O]) executeNodesWithEdges(ctx context.Context, exec stageExecution[I, O]) (nodeSet[O], error) {
	var set nodeSet[O]
	levels, err := stageLevels(exec)
	if err != nil {
		return set, err
	}

	for _, level := range levels {
		if len(set.failures) > 0 && exec.sb.failurePolicy != StageContinueWithPartial {
			exec.skip(level)
			continue
		}
		levelExec := exec
		levelExec.nodes = c.orderStageNodes(level)
		levelSet := c.executeNodes(ctx, levelExec)
		set.failures = append(set.failures, levelSet.failures...)
		if levelSet.ok {
			set.add(levelSet.result, c.mergeFunc)
		}
	}
	return set, nil
}

// stageLevels groups a stage's nodes by dependency depth.
func stageLevels[I, O any](exec stageExecution[I, O]) ([][]*cascadeNode[I, O], error) {
	nodeMap := make(map[string]*cascadeNode[I, O])
	for _, n := range exec.sb.nodes {
		nodeMap[n.name] = n
	}

	inDegree := make(map[string]int)
	dependents := make(map[string][]string)
	for _, n := range exec.sb.nodes {
		if _, exists := inDegree[n.name]; !exists {
			inDegree[n.name] = 0
		}
	}
	for _, e := range exec.sb.edges {
		if _, ok := nodeMap[e.from]; !ok {
			return nil, fmt.Errorf("stage %q: edge references unknown node %q", exec.name, e.from)
		}
		if _, ok := nodeMap[e.to]; !ok {
			return nil, fmt.Errorf("stage %q: edge references unknown node %q", exec.name, e.to)
		}
		inDegree[e.to]++
		dependents[e.from] = append(dependents[e.from], e.to)
	}

	var levels [][]*cascadeNode[I, O]
	var queue []string
	for _, n := range exec.nodes {
		if inDegree[n.name] == 0 {
			queue = append(queue, n.name)
		}
	}
	scheduled := 0
	for len(queue) > 0 {
		level := make([]*cascadeNode[I, O], 0, len(queue))
		var next []string
		for _, name := range queue {
			level = append(level, nodeMap[name])
			for _, dep := range dependents[name] {
				inDegree[dep]--
				if inDegree[dep] == 0 {
					next = append(next, dep)
				}
			}
		}
		levels = append(levels, level)
		scheduled += len(queue)
		queue = next
	}

	// A node left unscheduled means a cycle: skipping it silently would drop part
	// of the graph, so surface an explicit error instead.
	if scheduled < len(exec.sb.nodes) {
		return nil, fmt.Errorf("stage %q: cycle detected in stage edges", exec.name)
	}
	return levels, nil
}
