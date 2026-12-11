package webindex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	// jsonArtifactTemporaryMarker distinguishes current publisher candidates from unrelated files that share the legacy prefix.
	jsonArtifactTemporaryMarker = ".webindex-candidate"
)

// jsonArtifact keeps each value bound to its destination until the complete set has encoded successfully.
type jsonArtifact struct {
	path  string
	value any
}

// encodedJSONArtifact carries deterministic bytes into the shared publication transaction.
type encodedJSONArtifact struct {
	encode func() ([]byte, error)
	path   string
	data   []byte
}

// preparedJSONArtifact retains enough prior state to restore an all-or-nothing publication attempt.
type preparedJSONArtifact struct {
	path           string
	temporaryPath  string
	previousData   []byte
	previousExists bool
	changed        bool
}

// jsonCandidateFile keeps staging coupled to the ordered operations that make a candidate safe to publish.
type jsonCandidateFile interface {
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

// publishJSONArtifacts encodes every artifact before touching the filesystem,
// so an invalid later value cannot leave an earlier artifact partially updated.
func publishJSONArtifacts(artifacts []jsonArtifact) (bool, error) {
	return publishJSONArtifactsContext(context.Background(), artifacts)
}

// publishJSONArtifactsContext keeps lock waits cancelable while preserving the original background-context helper for focused callers.
func publishJSONArtifactsContext(ctx context.Context, artifacts []jsonArtifact) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	encoded, err := encodeJSONArtifacts(artifacts)
	if err != nil {
		return false, err
	}
	return publishEncodedJSONArtifactsContext(ctx, encoded, os.Rename)
}

// publishEncodedJSONArtifacts stages the complete changed set before rename and restores prior files if any rename fails.
func publishEncodedJSONArtifacts(encoded []encodedJSONArtifact, rename func(string, string) error) (bool, error) {
	return publishEncodedJSONArtifactsContext(context.Background(), encoded, rename)
}

// publishEncodedJSONArtifactsContext serializes every overlapping output directory before snapshots are read or candidates are renamed.
func publishEncodedJSONArtifactsContext(ctx context.Context, encoded []encodedJSONArtifact, rename func(string, string) error) (changed bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := validateEncodedJSONArtifactPaths(encoded); err != nil {
		return false, err
	}
	locks, err := acquireArtifactDirectoryLocks(ctx, encoded)
	if err != nil {
		return false, err
	}
	defer func() {
		if releaseErr := releaseArtifactDirectoryLocks(locks); releaseErr != nil {
			err = errors.Join(err, releaseErr)
		}
	}()
	return publishEncodedJSONArtifactsLocked(ctx, encoded, rename)
}

// publishEncodedJSONArtifactsLocked performs the transaction while its caller owns every directory lock for the output set.
func publishEncodedJSONArtifactsLocked(ctx context.Context, encoded []encodedJSONArtifact, rename func(string, string) error) (bool, error) {
	return publishEncodedJSONArtifactsLockedValidated(ctx, encoded, rename, nil)
}

// publishEncodedJSONArtifactsLockedValidated performs a final optional freshness check after every candidate is durable but before the first visible rename.
func publishEncodedJSONArtifactsLockedValidated(ctx context.Context, encoded []encodedJSONArtifact, rename func(string, string) error, validate func(context.Context) error) (bool, error) {
	return publishJSONFromSnapshots(ctx, encoded, nil, rename, validate)
}

// publishJSONFromSnapshots can reuse previous bytes read under the same publication locks.
func publishJSONFromSnapshots(ctx context.Context, encoded []encodedJSONArtifact, prior [][]byte, rename func(string, string) error, validate func(context.Context) error) (changed bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := scavengeJSONArtifactCandidates(encoded); err != nil {
		return false, err
	}
	var batch *candidateSyncGroup
	if prior != nil {
		batch = &candidateSyncGroup{}
		defer func() { err = joinArtifactErrors(err, batch.close()) }()
	}
	prepared := make([]preparedJSONArtifact, len(encoded))
	defer cleanupPreparedJSONArtifacts(prepared)
	preparationErrors := make([]error, len(encoded))
	var workers sync.WaitGroup
	for i, artifact := range encoded {
		workers.Go(func() {
			if err := ctx.Err(); err != nil {
				preparationErrors[i] = err
				return
			}
			if artifact.encode != nil {
				artifact.data, preparationErrors[i] = artifact.encode()
				if preparationErrors[i] != nil {
					return
				}
			}
			if i < len(prior) && prior[i] != nil {
				prepared[i], preparationErrors[i] = stageJSONArtifact(artifact, prior[i], true, batch)
			} else {
				prepared[i], preparationErrors[i] = prepareJSONArtifactWithGroup(artifact, batch)
			}
		})
	}
	workers.Wait()
	if err := joinArtifactErrors(preparationErrors...); err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if batch != nil {
		if err := verifyDurableCandidates(ctx, batch.flush, validate); err != nil {
			return false, err
		}
	} else if validate != nil {
		if err := validate(ctx); err != nil {
			return false, err
		}
	}

	published := make([]preparedJSONArtifact, 0, len(prepared))
	for _, artifact := range prepared {
		if !artifact.changed {
			continue
		}
		if err := ctx.Err(); err != nil {
			rollbackErr := rollbackJSONArtifactsLocked(published)
			return false, errors.Join(err, rollbackErr)
		}
		if err := rename(artifact.temporaryPath, artifact.path); err != nil {
			rollbackErr := rollbackJSONArtifactsLocked(published)
			if rollbackErr != nil {
				return false, fmt.Errorf("publish artifact %q: %w; rollback failed: %v", artifact.path, err, rollbackErr)
			}
			return false, fmt.Errorf("publish artifact %q: %w", artifact.path, err)
		}
		artifact.temporaryPath = ""
		published = append(published, artifact)
		if err := ctx.Err(); err != nil {
			rollbackErr := rollbackJSONArtifactsLocked(published)
			return false, errors.Join(err, rollbackErr)
		}
	}
	if err := ctx.Err(); err != nil {
		rollbackErr := rollbackJSONArtifactsLocked(published)
		return false, errors.Join(err, rollbackErr)
	}
	return len(published) > 0, nil
}

// verifyDurableCandidates overlaps source verification with the storage flush after all private bytes are staged.
// If storage finishes last, publication requires another current source check. Every exit waits for the file handles.
func verifyDurableCandidates(ctx context.Context, flush func() error, validate func(context.Context) error) error {
	if validate == nil {
		return flush()
	}
	flushed := make(chan error, 1)
	go func() { flushed <- flush() }()
	err := validate(ctx)
	select {
	case flushErr := <-flushed:
		return joinArtifactErrors(err, flushErr)
	default:
		if err = joinArtifactErrors(err, <-flushed); err != nil {
			return err
		}
		return validate(ctx)
	}
}

// validateEncodedJSONArtifactPaths rejects one physical destination serving multiple artifact roles before lock files or candidates are created.
func validateEncodedJSONArtifactPaths(encoded []encodedJSONArtifact) error {
	type artifactIdentity struct {
		path     string
		original string
		info     os.FileInfo
	}
	seen := make([]artifactIdentity, 0, len(encoded))
	for _, artifact := range encoded {
		if artifact.path == "" {
			continue
		}
		canonical, err := canonicalIndexCachePath(filepath.Clean(artifact.path))
		if err != nil {
			return fmt.Errorf("resolve JSON artifact path %q: %w", artifact.path, err)
		}
		info, statErr := os.Stat(canonical)
		if statErr != nil && !os.IsNotExist(statErr) {
			return fmt.Errorf("inspect JSON artifact path %q: %w", artifact.path, statErr)
		}
		for _, previous := range seen {
			sameFile := info != nil && previous.info != nil && os.SameFile(info, previous.info)
			if indexCachePathsEqual(canonical, previous.path) || sameFile {
				return fmt.Errorf("JSON artifact paths %q and %q resolve to the same destination %q", previous.original, artifact.path, canonical)
			}
		}
		seen = append(seen, artifactIdentity{path: canonical, original: artifact.path, info: info})
	}
	return nil
}

// encodeJSONArtifacts validates the complete artifact set in memory before
// publication and keeps generated JSON byte-stable with a final newline.
func encodeJSONArtifacts(artifacts []jsonArtifact) ([]encodedJSONArtifact, error) {
	encoded := make([]encodedJSONArtifact, 0, len(artifacts))
	for _, artifact := range artifacts {
		if artifact.path == "" {
			continue
		}
		data, err := json.MarshalIndent(artifact.value, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("encode JSON artifact %q: %w", artifact.path, err)
		}
		data = append(data, '\n')
		encoded = append(encoded, encodedJSONArtifact{path: artifact.path, data: data})
	}
	return encoded, nil
}

// prepareJSONArtifact writes a same-directory candidate while its caller owns the directory lock and retains enough state to roll back failure.
func prepareJSONArtifact(artifact encodedJSONArtifact) (preparedJSONArtifact, error) {
	return prepareJSONArtifactWithGroup(artifact, nil)
}

// prepareJSONArtifactWithGroup stages disk contents for one coordinated file transaction.
func prepareJSONArtifactWithGroup(artifact encodedJSONArtifact, batch *candidateSyncGroup) (preparedJSONArtifact, error) {
	existing, err := os.ReadFile(artifact.path)
	if err != nil && !os.IsNotExist(err) {
		return preparedJSONArtifact{}, fmt.Errorf("read existing artifact %q: %w", artifact.path, err)
	}
	return stageJSONArtifact(artifact, existing, err == nil, batch)
}

// stageJSONArtifact retains the generation observed under the publication lock for rollback.
func stageJSONArtifact(artifact encodedJSONArtifact, existing []byte, exists bool, batch *candidateSyncGroup) (preparedJSONArtifact, error) {
	prepared := preparedJSONArtifact{path: artifact.path, previousExists: exists, previousData: existing}
	if exists && bytes.Equal(existing, artifact.data) {
		return prepared, nil
	}
	dir := filepath.Dir(artifact.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return preparedJSONArtifact{}, fmt.Errorf("create artifact directory %q: %w", dir, err)
	}
	temporary, err := os.CreateTemp(dir, jsonArtifactTemporaryPattern(artifact.path))
	if err != nil {
		return preparedJSONArtifact{}, fmt.Errorf("create temporary artifact for %q: %w", artifact.path, err)
	}
	prepared.temporaryPath = temporary.Name()
	prepared.changed = true
	if err := writeJSONCandidate(groupedCandidateFile{temporary, batch}, artifact.path, artifact.data); err != nil {
		_ = os.Remove(prepared.temporaryPath)
		return preparedJSONArtifact{}, err
	}
	return prepared, nil
}

// jsonArtifactTemporaryPattern reserves a recognizable suffix so future crash leftovers can be distinguished from ordinary files.
func jsonArtifactTemporaryPattern(path string) string {
	return jsonArtifactTemporaryPrefix(path) + "*" + jsonArtifactTemporaryMarker
}

// jsonArtifactTemporaryPrefix keeps every candidate tied to exactly one destination basename.
func jsonArtifactTemporaryPrefix(path string) string {
	return "." + filepath.Base(path) + ".tmp-"
}

// scavengeJSONArtifactCandidates removes candidates abandoned by crashed publishers with at most one directory scan per artifact set.
func scavengeJSONArtifactCandidates(artifacts []encodedJSONArtifact) error {
	type artifactDirectoryCandidates struct {
		directory string
		prefixes  []string
	}
	directoryIndexes := make(map[string]int, len(artifacts))
	directories := make([]artifactDirectoryCandidates, 0, len(artifacts))
	for _, artifact := range artifacts {
		if artifact.path == "" {
			continue
		}
		directory := filepath.Clean(filepath.Dir(artifact.path))
		index, exists := directoryIndexes[directory]
		if !exists {
			index = len(directories)
			directoryIndexes[directory] = index
			directories = append(directories, artifactDirectoryCandidates{directory: directory})
		}
		directories[index].prefixes = append(directories[index].prefixes, jsonArtifactTemporaryPrefix(artifact.path))
	}
	var cleanupErrors []error
	for _, candidates := range directories {
		entries, err := os.ReadDir(candidates.directory)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("inspect temporary artifacts in %q: %w", candidates.directory, err))
			continue
		}
		for _, entry := range entries {
			if !matchesJSONArtifactTemporaryCandidate(entry.Name(), candidates.prefixes) {
				continue
			}
			info, infoErr := entry.Info()
			if os.IsNotExist(infoErr) {
				continue
			}
			candidatePath := filepath.Join(candidates.directory, entry.Name())
			if infoErr != nil {
				cleanupErrors = append(cleanupErrors, fmt.Errorf("inspect temporary artifact %q: %w", candidatePath, infoErr))
				continue
			}
			if !info.Mode().IsRegular() {
				continue
			}
			if removeErr := os.Remove(candidatePath); removeErr != nil && !os.IsNotExist(removeErr) {
				cleanupErrors = append(cleanupErrors, fmt.Errorf("remove temporary artifact %q: %w", candidatePath, removeErr))
			}
		}
	}
	return errors.Join(cleanupErrors...)
}

// matchesJSONArtifactTemporaryCandidate reports whether a name belongs to any artifact in one locked directory transaction.
func matchesJSONArtifactTemporaryCandidate(name string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if isJSONArtifactTemporaryCandidate(name, prefix) {
			return true
		}
	}
	return false
}

// isJSONArtifactTemporaryCandidate recognizes only candidates carrying the publisher's provenance marker.
func isJSONArtifactTemporaryCandidate(name string, prefix string) bool {
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	random := strings.TrimPrefix(name, prefix)
	return strings.HasSuffix(random, jsonArtifactTemporaryMarker) && strings.TrimSuffix(random, jsonArtifactTemporaryMarker) != ""
}

// groupedCandidateFile lets the transaction coordinate the hardware flush across its private candidates.
type groupedCandidateFile struct {
	*os.File
	group *candidateSyncGroup
}

// Sync hands the file to the transaction's durability boundary.
func (f groupedCandidateFile) Sync() error { return f.group.sync(f.File) }

// writeJSONCandidate completes and syncs a candidate before it can replace a visible artifact.
func writeJSONCandidate(temporary jsonCandidateFile, destination string, data []byte) error {
	if err := temporary.Chmod(0o644); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("set temporary artifact permissions for %q: %w", destination, err)
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write temporary artifact for %q: %w", destination, err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("sync temporary artifact for %q: %w", destination, err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close temporary artifact for %q: %w", destination, err)
	}
	return nil
}

// cleanupPreparedJSONArtifacts removes candidates that were skipped or never published.
func cleanupPreparedJSONArtifacts(prepared []preparedJSONArtifact) {
	for _, artifact := range prepared {
		if artifact.temporaryPath != "" {
			_ = os.Remove(artifact.temporaryPath)
		}
	}
}

// rollbackJSONArtifactsLocked restores the exact pre-publication set when a later artifact cannot be renamed.
func rollbackJSONArtifactsLocked(published []preparedJSONArtifact) error {
	var rollbackErrors []error
	for index := len(published) - 1; index >= 0; index-- {
		artifact := published[index]
		if !artifact.previousExists {
			if err := os.Remove(artifact.path); err != nil && !os.IsNotExist(err) {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("remove newly published artifact %q: %w", artifact.path, err))
			}
			continue
		}
		if _, err := publishEncodedJSONArtifactsLocked(context.Background(), []encodedJSONArtifact{{path: artifact.path, data: artifact.previousData}}, os.Rename); err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("restore artifact %q: %w", artifact.path, err))
		}
	}
	return errors.Join(rollbackErrors...)
}
