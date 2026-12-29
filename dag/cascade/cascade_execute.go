package cascade

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Execute runs the cascade: stages execute sequentially, nodes within each stage execute concurrently, and advance conditions control stage progression.
//
// Only stages that produce a result change the accumulated value. The error is non-nil when a stage fails under [StageFailureAbort], the final stage fails, ctx ends before the cascade completes, or stages failed and none produced a result; the returned value holds the results of the successful stages. Every stage failure, tolerated or not, is in [CascadeTrace.StageErrors].
func (c *Cascade[I, O]) Execute(ctx context.Context, input I) (O, *CascadeTrace, error) {
	start := time.Now()
	trace := &CascadeTrace{
		NodeResults: make(map[string]CascadeNodeTrace),
		StageErrors: make(map[string]error),
	}
	run := cascadeRun[I, O]{cascade: c, trace: trace}
	err := run.stages(ctx, input)
	trace.TotalDuration = time.Since(start)
	c.computeTotalCost(trace)
	return run.accumulated, trace, err
}

// cascadeRun is the state of one Execute call.
type cascadeRun[I, O any] struct {
	cascade     *Cascade[I, O]
	trace       *CascadeTrace
	accumulated O
	produced    bool
}

func (r *cascadeRun[I, O]) stages(ctx context.Context, input I) error {
	var failures []error
	exitedEarly := false
	final := r.cascade.finalStage

	for i, spec := range r.cascade.stages {
		if err := ctx.Err(); err != nil {
			r.skip(r.cascade.stages[i:]...)
			if final != nil {
				r.skip(final)
			}
			return errors.Join(append(failures, err)...)
		}
		if exitedEarly {
			r.skip(spec)
			continue
		}

		advanceFn, err := r.stage(ctx, spec, input)
		if err != nil {
			err = fmt.Errorf("stage %q failed: %w", spec.name, err)
			failures = append(failures, err)
			switch r.cascade.onFailure {
			case StageFailureSkipToFinal:
				exitedEarly = true
			case StageFailureContinue:
			default:
				return err
			}
			continue
		}

		if advanceFn != nil && !advanceFn(r.accumulated) {
			exitedEarly = true
			r.trace.EarlyExit = true
			r.trace.ExitedAtStage = spec.name
		}
	}

	if final != nil {
		if err := ctx.Err(); err != nil {
			r.skip(final)
			return errors.Join(append(failures, err)...)
		}
		if _, err := r.stage(ctx, final, input); err != nil {
			return fmt.Errorf("final stage %q failed: %w", final.name, err)
		}
	}

	if !r.produced {
		return errors.Join(failures...)
	}
	return nil
}

// stage executes spec, merges its result if it produced one and records its failure.
func (r *cascadeRun[I, O]) stage(ctx context.Context, spec *stageSpec[I, O], input I) (func(O) bool, error) {
	outcome, traces, advanceFn := r.cascade.executeStage(ctx, spec, input)
	for k, v := range traces {
		r.trace.NodeResults[k] = v
	}
	r.trace.StagesExecuted = append(r.trace.StagesExecuted, spec.name)
	if outcome.err != nil {
		r.trace.StageErrors[spec.name] = outcome.err
		return nil, outcome.err
	}
	if outcome.ok {
		if r.cascade.mergeFunc != nil {
			r.accumulated = r.cascade.mergeFunc(r.accumulated, outcome.result)
		} else {
			r.accumulated = outcome.result
		}
		r.produced = true
	}
	return advanceFn, nil
}

func (r *cascadeRun[I, O]) skip(specs ...*stageSpec[I, O]) {
	for _, spec := range specs {
		r.trace.StagesSkipped = append(r.trace.StagesSkipped, spec.name)
	}
}
