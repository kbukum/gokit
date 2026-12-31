package dag

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// PipelineLoader loads pipeline definitions by name.
type PipelineLoader interface {
	Load(name string) (*Pipeline, error)
}

// FilePipelineLoader loads pipelines from YAML files on disk.
type FilePipelineLoader struct {
	dirs []string
}

// NewFilePipelineLoader creates a loader that searches the given directories for pipeline YAML files.
func NewFilePipelineLoader(dirs ...string) PipelineLoader {
	return &FilePipelineLoader{dirs: dirs}
}

// Load searches for {name}.yaml or {name}.yml in each configured directory, directly first and then in subdirectories
// in lexical order. name is a file name, not a path. A matching file that cannot be read or parsed is an error.
func (l *FilePipelineLoader) Load(name string) (*Pipeline, error) {
	if !filepath.IsLocal(name) || strings.ContainsAny(name, `/\`) {
		return nil, fmt.Errorf("dag: invalid pipeline name %q", name)
	}
	for _, dir := range l.dirs {
		path, err := findPipeline(dir, name)
		if err != nil {
			return nil, fmt.Errorf("dag: searching %s: %w", dir, err)
		}
		if path != "" {
			return loadPipelineFile(path)
		}
	}
	return nil, fmt.Errorf("dag: pipeline %q not found in %v", name, l.dirs)
}

// findPipeline returns the path of name's definition under dir, or "" when there is none.
func findPipeline(dir, name string) (string, error) {
	files := []string{name + ".yaml", name + ".yml"}
	for _, file := range files {
		path := filepath.Join(dir, file)
		_, err := os.Stat(path)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	var found string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && slices.Contains(files, d.Name()) {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return found, err
}

func loadPipelineFile(path string) (*Pipeline, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p Pipeline
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("dag: parsing %s: %w", path, err)
	}
	return &p, nil
}

// LoadPipeline loads a pipeline from the first of the given files that exists.
func LoadPipeline(name string, paths ...string) (*Pipeline, error) {
	for _, path := range paths {
		p, err := loadPipelineFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		return p, err
	}
	return nil, fmt.Errorf("dag: pipeline %q not found in provided paths", name)
}

// ResolvePipeline converts a Pipeline definition into an executable Graph.
// It resolves includes recursively and looks up node implementations from the registry.
// Optional nodes not found in the registry get a placeholder that returns ErrUnavailable.
func ResolvePipeline(p *Pipeline, registry *Registry, loader PipelineLoader) (*Graph, error) {
	rs := &resolver{
		registry: registry,
		loader:   loader,
		stack:    make(map[string]bool), // current recursion path (cycle detection)
		resolved: make(map[string]bool), // already fully resolved (dedup)
	}
	return rs.resolve(p)
}

// resolver carries the include-resolution state across the recursive graph build.
type resolver struct {
	registry *Registry
	loader   PipelineLoader
	stack    map[string]bool
	resolved map[string]bool
}

func (rs *resolver) resolve(p *Pipeline) (*Graph, error) {
	if rs.stack[p.Name] {
		return nil, fmt.Errorf("dag: circular include detected for pipeline %q", p.Name)
	}
	rs.stack[p.Name] = true
	defer delete(rs.stack, p.Name)

	g := &Graph{
		Nodes:    make(map[string]Node),
		NodeDefs: make(map[string]NodeDef),
	}

	// Resolve includes first
	for _, includeName := range p.Includes {
		if rs.resolved[includeName] {
			continue // already resolved in a different branch (diamond)
		}

		sub, err := rs.loader.Load(includeName)
		if err != nil {
			return nil, fmt.Errorf("dag: loading include %q: %w", includeName, err)
		}

		subGraph, err := rs.resolve(sub)
		if err != nil {
			return nil, err
		}

		// Merge sub-graph into main graph
		for name, node := range subGraph.Nodes {
			if _, exists := g.Nodes[name]; exists {
				continue // dedup: first wins (diamond includes)
			}
			g.Nodes[name] = node
		}
		for name, def := range subGraph.NodeDefs {
			if _, exists := g.NodeDefs[name]; !exists {
				g.NodeDefs[name] = def
			}
		}
		g.Edges = append(g.Edges, subGraph.Edges...)
	}

	// Resolve this pipeline's nodes
	for _, def := range p.Nodes {
		if _, exists := g.Nodes[def.Component]; exists {
			continue // already added via include
		}

		node, ok := rs.registry.Get(def.Component)
		if !ok {
			if def.Optional {
				// Insert placeholder — node stays in graph, returns ErrUnavailable at runtime
				g.Nodes[def.Component] = NewUnavailableNode(def.Component)
			} else {
				return nil, fmt.Errorf("dag: component %q not found in registry", def.Component)
			}
		} else {
			g.Nodes[def.Component] = node
		}

		g.NodeDefs[def.Component] = def

		for _, dep := range def.DependsOn {
			g.Edges = append(g.Edges, Edge{From: dep, To: def.Component})
		}
	}

	rs.resolved[p.Name] = true
	return g, nil
}
