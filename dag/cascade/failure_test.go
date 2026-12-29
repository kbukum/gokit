package cascade

import (
	"context"
	"errors"
	"testing"

	"github.com/kbukum/gokit/dag/status"
)

type cascadeStage = StageBuilder[analysisInput, analysisResult]

func scored(b *cascadeStage, name string, confidence float64) {
	b.AddNode(name, newTestProvider(name, func(context.Context, analysisInput) (analysisResult, error) {
		return analysisResult{Confidence: confidence}, nil
	}))
}

func failing(b *cascadeStage, name string, err error) {
	b.AddNode(name, newTestProvider(name, func(context.Context, analysisInput) (analysisResult, error) {
		return analysisResult{}, err
	}))
}

func TestCascadeKeepsEarlierResultWhenLaterStageProducesNone(t *testing.T) {
	broken := errors.New("broken")
	for name, stage := range map[string]func(*cascadeStage){
		"empty": func(*cascadeStage) {},
		"all nodes failed": func(b *cascadeStage) {
			b.OnFailure(ContinueWithPartial())
			failing(b, "f", broken)
		},
		"failed edge level": func(b *cascadeStage) {
			b.OnFailure(ContinueWithPartial())
			scored(b, "first", 0.8)
			failing(b, "second", broken)
			b.Edge("first", "second")
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := NewCascade[analysisInput, analysisResult]().
				Stage("good", func(b *cascadeStage, _ analysisInput) { scored(b, "g", 0.8) }).
				Stage("next", func(b *cascadeStage, _ analysisInput) { stage(b) }).
				OnStageFailure(ContinueOnFailure()).
				Build()

			result, _, err := c.Execute(context.Background(), analysisInput{})
			if err != nil || result.Confidence != 0.8 {
				t.Fatalf("result = %+v, err = %v, want the earlier 0.8", result, err)
			}
		})
	}
}

func TestCascadeAbortsStageOnAnyNodeFailure(t *testing.T) {
	broken := errors.New("broken")
	ran := false
	c := NewCascade[analysisInput, analysisResult]().
		Stage("mixed", func(b *cascadeStage, _ analysisInput) {
			scored(b, "first", 0.5)
			failing(b, "failed", broken)
			b.AddNode("dependent", newTestProvider("dependent", func(context.Context, analysisInput) (analysisResult, error) {
				ran = true
				return analysisResult{}, nil
			}))
			b.Edge("failed", "dependent")
		}).
		Build()

	result, trace, err := c.Execute(context.Background(), analysisInput{})
	if !errors.Is(err, broken) || result.Confidence != 0 {
		t.Fatalf("result = %+v, err = %v, want the node error", result, err)
	}
	if ran || trace.NodeResults["dependent"].Status != status.Skipped {
		t.Fatalf("dependent ran = %v, status = %q, want skipped", ran, trace.NodeResults["dependent"].Status)
	}
	if !errors.Is(trace.StageErrors["mixed"], broken) {
		t.Fatalf("StageErrors = %v", trace.StageErrors)
	}
}

func TestCascadeReportsFailures(t *testing.T) {
	broken := errors.New("broken")
	failingStage := func(b *cascadeStage, _ analysisInput) { failing(b, "f", broken) }

	t.Run("tolerated everywhere", func(t *testing.T) {
		c := NewCascade[analysisInput, analysisResult]().Stage("one", failingStage).OnStageFailure(ContinueOnFailure()).Build()
		if _, _, err := c.Execute(context.Background(), analysisInput{}); !errors.Is(err, broken) {
			t.Fatalf("err = %v, want the failure when nothing succeeded", err)
		}
	})
	t.Run("final stage", func(t *testing.T) {
		c := NewCascade[analysisInput, analysisResult]().
			Stage("one", func(b *cascadeStage, _ analysisInput) { scored(b, "g", 0.4) }).
			FinalStage("final", failingStage).
			Build()
		result, _, err := c.Execute(context.Background(), analysisInput{})
		if !errors.Is(err, broken) || result.Confidence != 0.4 {
			t.Fatalf("result = %+v, err = %v, want the final stage error and the earlier result", result, err)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		c := NewCascade[analysisInput, analysisResult]().
			Stage("one", func(b *cascadeStage, _ analysisInput) { scored(b, "g", 0.4) }).
			Build()
		if _, _, err := c.Execute(ctx, analysisInput{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})
}
