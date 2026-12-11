package webindex

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/tools/go/packages"
)

// BuildCache identifies the two private cache files owned by a build.
type BuildCache struct {
	AnalysisPath string
	EditsPath    string
	// EmbedCandidate is an optional private staging path for the embedding source. On a contract
	// edit the indexer can stage the compiler's copy alongside its own artifact writes.
	// BuildResult.EmbedPrepared reports when the caller may atomically install that copy.
	EmbedCandidate string
}

// BuildResult reports the indexed contract and can verify the files a build stages for embedding.
type BuildResult struct {
	EmbedPrepared bool
	Summary
	verified [3][]byte
}

// VerifyArtifacts checks a build's staged bytes against the canonical generation. A false
// result with no error means that the caller must validate its staged JSON directly.
func (r BuildResult) VerifyArtifacts(manifest, diagnostics, document []byte) (bool, error) {
	if r.verified[0] == nil {
		return false, nil
	}
	for i, data := range [3][]byte{manifest, diagnostics, document} {
		if !bytes.Equal(data, r.verified[i]) {
			return false, fmt.Errorf("staged API index artifacts differ from the verified generation")
		}
	}
	return true, nil
}

// RunCachedBuild updates the same artifacts as RunCached and retains checked edits across build processes.
func RunCachedBuild(ctx context.Context, opts IndexOptions, files BuildCache) (BuildResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return BuildResult{}, err
	}
	if err := sourceBuildEnvironmentError(os.Getenv("GOFLAGS")); err != nil {
		return BuildResult{}, err
	}
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return BuildResult{}, err
	}
	path, err := validatedIndexCachePath(root, opts, files.AnalysisPath)
	if err != nil {
		return BuildResult{}, err
	}
	planPath, err := validatedIndexCachePath(root, opts, files.EditsPath)
	if err != nil {
		return BuildResult{}, err
	}
	if files.EmbedCandidate != "" {
		if !filepath.IsAbs(files.EmbedCandidate) {
			return BuildResult{}, fmt.Errorf("embed candidate path must be absolute")
		}
		if err := validateIndexCacheDestination(root, files.EmbedCandidate, opts); err != nil {
			return BuildResult{}, err
		}
	}
	canEdit := len(opts.OpenAPI.Operations) == 0 && path != "" && planPath != "" && opts.OutPath != "" && opts.DiagnosticsPath != "" && opts.OpenAPIPath != ""
	if path != "" && planPath != "" {
		outputs := []encodedJSONArtifact{{path: path}, {path: planPath}, {path: opts.OutPath}, {path: opts.DiagnosticsPath}, {path: opts.OpenAPIPath}, {path: files.EmbedCandidate}}
		if err := validateEncodedJSONArtifactPaths(outputs); err != nil {
			return BuildResult{}, err
		}
	}
	if canEdit {
		if report, hit, err := refreshCachedContracts(ctx, root, opts, planPath, files.EmbedCandidate); hit || err != nil {
			return report, err
		}
	}
	cache, err := fingerprintIndexCacheSession(ctx, root, opts, path)
	if err != nil {
		return BuildResult{}, err
	}
	var remember func(Manifest, OpenAPIDocument, []encodedJSONArtifact, []typedSourceRange, []*packages.Package)
	if canEdit && cache != nil {
		remember = func(m Manifest, d OpenAPIDocument, artifacts []encodedJSONArtifact, _ []typedSourceRange, loaded []*packages.Package) {
			if p := captureContractEdits(cache, loaded, m, d, artifacts); p != nil {
				if data, ok := encodeContractEdits(p); ok {
					// This optional cache can be recreated after an interrupted write.
					_, _ = publishEncodedJSONArtifactsContext(ctx, []encodedJSONArtifact{{path: planPath, data: data}}, os.Rename)
				}
			}
		}
	}
	m, err := runIndexSnapshot(ctx, root, opts, cache, nil, remember)
	return BuildResult{Summary: Summary{Operations: len(m.Operations), Schemas: len(m.Schemas), Diagnostics: len(m.Diagnostics)}}, err
}
