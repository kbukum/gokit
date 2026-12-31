package dag

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kbukum/gokit/dag/status"
)

func graphOf(edges []Edge, nodes ...Node) *Graph {
	g := &Graph{Nodes: map[string]Node{}, NodeDefs: map[string]NodeDef{}, Edges: edges}
	for _, n := range nodes {
		g.Nodes[n.Name()] = n
	}
	return g
}

func TestEngineRunsDependentsOfUpstreamsCompletedInEarlierCycles(t *testing.T) {
	g := graphOf([]Edge{{From: "load", To: "use"}},
		newFuncNode("load", func(_ context.Context, s *State) (any, error) { s.Set("data", 1); return 1, nil }),
		newFuncNode("use", func(context.Context, *State) (any, error) { return "used", nil }),
	)
	state := NewState()
	engine := &Engine{}
	if _, err := engine.ExecuteStreaming(context.Background(), g, state, func(string, *State) bool { return true }); err != nil {
		t.Fatal(err)
	}
	result, err := engine.ExecuteStreaming(context.Background(), g, state, func(name string, _ *State) bool { return name != "load" })
	if err != nil {
		t.Fatal(err)
	}
	if got := result.NodeResults["use"].Status; got != status.Completed {
		t.Fatalf("dependent status = %q, want completed", got)
	}
}

func TestEngineReportsCancellationAfterTheLastLevel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	g := graphOf(nil, newFuncNode("last", func(context.Context, *State) (any, error) { cancel(); return "done", nil }))
	if _, err := (&Engine{}).ExecuteBatch(ctx, g, NewState()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestToolReportsNodeFailures(t *testing.T) {
	broken := errors.New("broken")
	g := graphOf(nil, newFuncNode("fail", func(context.Context, *State) (any, error) { return nil, broken }))
	tool := AsTool(&Engine{}, g, ToolConfig[int, int]{
		Name:     "t",
		InputFn:  func(int, *State) {},
		OutputFn: func(*State) (int, error) { return 0, nil },
	})
	if _, err := tool.Execute(context.Background(), 1); !errors.Is(err, broken) {
		t.Fatalf("err = %v, want the node failure", err)
	}
}

func TestFilePipelineLoaderReportsBadFilesAndSearchesNestedDirs(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(nested, 0o750); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(nested, "deep.yaml"): "name: deep\n",
		filepath.Join(dir, "broken.yaml"):  "name: [\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	loader := NewFilePipelineLoader(dir)

	if p, err := loader.Load("deep"); err != nil || p.Name != "deep" {
		t.Fatalf("Load(deep) = %v, %v", p, err)
	}
	if _, err := loader.Load("broken"); err == nil || !strings.Contains(err.Error(), "parsing") {
		t.Fatalf("Load(broken) = %v, want the parse error", err)
	}
	for _, name := range []string{"../deep", "a/b/deep"} {
		if _, err := loader.Load(name); err == nil {
			t.Fatalf("Load(%q) accepted a path", name)
		}
	}
	if _, err := LoadPipeline("broken", filepath.Join(dir, "broken.yaml")); err == nil || !strings.Contains(err.Error(), "parsing") {
		t.Fatalf("LoadPipeline = %v, want the parse error", err)
	}
}
