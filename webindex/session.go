package webindex

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

// Session refreshes index files for a long-running editor or development process.
// Its zero value is ready to use. Refreshes on a session run sequentially.
type Session struct {
	mu       sync.Mutex
	previous *sessionGeneration
}

// sessionGeneration owns the last successful publication and the checked evidence for independent edits.
type sessionGeneration struct {
	shared             sharedSchemaState
	changedSchema      string
	projectedConsumers map[string]int
	inputs             indexCacheInputIdentities
	manifest           Manifest
	document           OpenAPIDocument
	artifacts          []encodedJSONArtifact
	sites              map[string][]responseSite
	consumers          map[string]int
	schemas            map[string]Schema
}

// Summary reports the size of an indexed contract without sharing mutable session data.
type Summary struct {
	Operations  int
	Schemas     int
	Diagnostics int
}

// Refresh updates the requested artifacts and returns contract counts, including available counts on a diagnostics error.
// It accepts fresh staging paths on each call. Optional changed file paths (absolute or relative to Root)
// let a watcher start work early. A full content check before publication detects missed events.
func (s *Session) Refresh(ctx context.Context, opts IndexOptions, changedFiles ...string) (Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, manifest, err := s.refresh(ctx, opts, changedFiles...)
	return Summary{Operations: len(manifest.Operations), Schemas: len(manifest.Schemas), Diagnostics: len(manifest.Diagnostics)}, err
}

// refresh distinguishes a reused contract from a full analysis for parity tests and benchmarks.
func (s *Session) refresh(ctx context.Context, opts IndexOptions, changedFiles ...string) (string, Manifest, error) {
	if previous := s.previous; previous != nil {
		kind, manifest, err := s.refreshWithEnvironment(ctx, opts, previous.inputs.goEnvironment, changedFiles)
		if err != errIndexCacheInputsChanged {
			return kind, manifest, err
		}
	}
	return s.refreshWithEnvironment(ctx, opts, nil, nil)
}

// refreshWithEnvironment can start an edit against the last verified toolchain settings. The locked publisher checks the current settings before making any output visible.
func (s *Session) refreshWithEnvironment(ctx context.Context, opts IndexOptions, predicted map[string]string, changedFiles []string) (string, Manifest, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", Manifest{}, err
	}
	if err := sourceBuildEnvironmentError(os.Getenv("GOFLAGS")); err != nil {
		return "", Manifest{}, err
	}
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return "", Manifest{}, err
	}
	if opts.SkipDir != nil || !standardIndexPackageDriver() || opts.OutPath == "" || opts.DiagnosticsPath == "" || opts.OpenAPIPath == "" {
		s.previous = nil
		manifest, err := Run(ctx, opts)
		return "full", manifest, err
	}
	var prior []indexCacheFileDigest
	if s.previous != nil {
		prior = s.previous.inputs.packageFiles
	}
	hints := indexCacheScanHints{files: prior, environment: predicted}
	if len(changedFiles) > 0 {
		hints.changed = make(map[string]bool, len(changedFiles))
		for _, path := range changedFiles {
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, path)
			}
			hints.changed[filepath.Clean(path)] = true
		}
	}
	inputs, covered, err := indexCacheInputHashesWithPrevious(ctx, root, opts, hints)
	if err != nil {
		return "", Manifest{}, err
	}
	if !covered {
		s.previous = nil
		manifest, err := Run(ctx, opts)
		return "full", manifest, err
	}
	cache := &indexCacheSession{
		root: root, options: opts, inputHash: inputs.exact, dependencyIdentity: inputs.dependency,
		sourceFiles: inputs.sourceFiles, packageFiles: inputs.packageFiles, inputFiles: inputs.inputFiles,
		goEnvironment: inputs.goEnvironment,
	}
	if g := s.previous; g != nil && inputs.ambient == g.inputs.ambient && inputs.dependency == g.inputs.dependency {
		g.artifacts[0].path, g.artifacts[1].path, g.artifacts[2].path = opts.OutPath, opts.DiagnosticsPath, opts.OpenAPIPath
		if inputs.exact == g.inputs.exact {
			// The locked publisher also repairs missing or externally changed outputs from the checked bytes.
			_, err := publishIndexCacheArtifacts(ctx, cache, g.artifacts)
			if err != nil {
				return "", Manifest{}, err
			}
			return "unchanged", g.manifest, nil
		}
		if path, old, current, ok := sessionChangedFile(g.inputs, inputs); ok && len(opts.OpenAPI.Operations) == 0 {
			if applied, err := g.updateShared(ctx, cache, inputs, path, old, current); applied || err != nil {
				if err == nil {
					g.inputs = inputs
				}
				if err != nil {
					return "", Manifest{}, err
				}
				return "schema", g.manifest, nil
			}
			if applied, err := g.updateResponse(ctx, cache, path, old, current); applied || err != nil {
				if err == nil {
					g.inputs = inputs
				}
				if err != nil {
					return "", Manifest{}, err
				}
				return "response", g.manifest, nil
			}
		}
	}
	if predicted != nil {
		return "", Manifest{}, errIndexCacheInputsChanged
	}
	var loaded []*packages.Package
	load := func(config *packages.Config, patterns ...string) ([]*packages.Package, error) {
		result, err := packages.Load(config, patterns...)
		loaded = result
		return result, err
	}
	manifest, err := runIndexSnapshot(ctx, root, opts, cache, load, func(manifest Manifest, document OpenAPIDocument, artifacts []encodedJSONArtifact, contractExpressions []typedSourceRange) {
		s.previous = nil
		if len(manifest.Diagnostics) > 0 {
			return
		}
		g := &sessionGeneration{inputs: inputs, manifest: manifest, document: document, artifacts: artifacts}
		g.indexResponseSites(root, loaded)
		simpleContracts := true
		for _, op := range manifest.Operations {
			if body := op.Inputs.Body; body != nil && body.Source != "web.Bind" {
				simpleContracts = false
				break
			}
		}
		if simpleContracts {
			g.shared = captureSharedContracts(inputs, loaded, contractExpressions)
		}
		s.previous = g
	})
	return "full", manifest, err
}

// sessionChangedFile requires one existing Go source edit and identical module, environment and composition inputs.
func sessionChangedFile(previous, current indexCacheInputIdentities) (path string, old, data []byte, ok bool) {
	if len(previous.inputFiles) != len(current.inputFiles) || len(previous.packageFiles) != len(current.packageFiles) {
		return
	}
	for i, p := range previous.inputFiles {
		n := current.inputFiles[i]
		if p.path != n.path || p.present != n.present || !bytes.Equal(p.data, n.data) {
			return
		}
	}
	for i, p := range previous.packageFiles {
		n := current.packageFiles[i]
		if p.path != n.path {
			return "", nil, nil, false
		}
		if p.sum != n.sum {
			if path != "" || !strings.HasSuffix(n.path, ".go") {
				return "", nil, nil, false
			}
			path, old, data = n.path, p.data, n.data
		}
	}
	return path, old, data, path != ""
}
