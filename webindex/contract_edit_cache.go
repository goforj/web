package webindex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// editPlanMagic versions the directory-independent binary encoding of checked response edit sites.
const editPlanMagic = "webindex-contract-edits-v2\n"

// encodeContractEdits covers metadata and offsets with the same checksum.
func encodeContractEdits(plan *contractEditPlan) ([]byte, bool) {
	var buf bytes.Buffer
	buf.WriteString(editPlanMagic)
	buf.Write(make([]byte, sha256.Size))
	start := buf.Len()
	if err := gob.NewEncoder(&buf).Encode(plan); err != nil || buf.Len() > indexCacheMaximumSize {
		return nil, false
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data[start:])
	copy(data[len(editPlanMagic):start], sum[:])
	return data, true
}

// readContractEdits treats partial and obsolete files as ordinary cache misses.
func readContractEdits(path string) *contractEditPlan {
	data, ok := readEditBytes(path)
	start := len(editPlanMagic) + sha256.Size
	if !ok || len(data) <= start || string(data[:len(editPlanMagic)]) != editPlanMagic {
		return nil
	}
	digest := sha256.Sum256(data[start:])
	if !bytes.Equal(data[len(editPlanMagic):start], digest[:]) {
		return nil
	}
	var plan contractEditPlan
	if err := gob.NewDecoder(bytes.NewReader(data[start:])).Decode(&plan); err != nil {
		return nil
	}
	return &plan
}

// matchesInputs verifies the complete proposed generation after candidates have been staged.
func (p *contractEditPlan) matchesInputs(cache *indexCacheSession) bool {
	if cache == nil || p.Dependency != cache.dependencyIdentity || p.Ambient != cache.ambient || p.Controls != responseControlDigest(cache.inputFiles) || len(p.Files) != len(cache.packageFiles) {
		return false
	}
	for i, f := range p.Files {
		if actual := cache.packageFiles[i]; f.Path != actual.path || f.Digest != actual.sum {
			return false
		}
	}
	return true
}

// predictContractEdit uses recent modification times only to select a file to try first.
// The final source fingerprint checks every file even if timestamps are preserved or misleading.
func (p *contractEditPlan) predictContractEdit(root string) (int, []byte) {
	type candidate struct {
		file  int
		mtime int64
	}
	recent := make([]candidate, 0, len(p.Files))
	for i, f := range p.Files {
		relative, err := filepath.Rel(root, f.Path)
		if (len(f.Sites) == 0 && f.Schema == nil) || err != nil || !filepath.IsLocal(relative) || filepath.Ext(relative) != ".go" {
			continue
		}
		if info, err := os.Stat(f.Path); err == nil && info.Mode().IsRegular() {
			recent = append(recent, candidate{i, info.ModTime().UnixNano()})
		}
	}
	sort.Slice(recent, func(i, j int) bool { return recent[i].mtime > recent[j].mtime })
	for _, c := range recent[:min(len(recent), 4)] {
		f := p.Files[c.file]
		data, ok := readEditBytes(f.Path)
		if ok && sha256.Sum256(data) != f.Digest {
			return c.file, data
		}
	}
	return -1, nil
}

// readEditBytes sizes regular files before reading, avoiding repeated growth for multi-megabyte contracts.
func readEditBytes(path string) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > indexCacheMaximumSize {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > indexCacheMaximumSize {
		return nil, false
	}
	data := make([]byte, info.Size())
	if _, err = io.ReadFull(f, data); err != nil {
		return nil, false
	}
	var tail [1]byte
	n, err := f.Read(tail[:])
	return data, n == 0 && err == io.EOF
}

// applyResponseEdit patches the checked JSON tokens and advances every affected source and artifact offset.
func (p *contractEditPlan) applyResponseEdit(file int, data []byte, artifacts []encodedJSONArtifact) bool {
	f := &p.Files[file]
	for i, site := range f.Sites {
		name, ok := site.editedName(f, data)
		if !ok {
			continue
		}
		if site.Scope < 0 || site.Scope >= len(p.Scopes) {
			return false
		}
		targets := p.Scopes[site.Scope]
		oldRef, nextRef := targets[site.Name], targets[name]
		if nextRef == "" || oldRef == "" {
			return false
		}
		if oldRef == nextRef || p.Consumers[oldRef] < 2 || p.Projected[oldRef] < 2 || p.Projected[nextRef] < 1 {
			return false
		}
		patches := map[int][]contractStringEdit{
			0: {{site.TypeOffset, site.Name, name}, {site.RefOffset, oldRef, nextRef}},
			2: {{site.SpecOffset, oldRef, nextRef}},
		}
		var next [3][]byte
		var workers sync.WaitGroup
		for role, changes := range patches {
			workers.Go(func() {
				if b, ok := spliceContractStrings(artifacts[role].data, changes); ok {
					next[role] = b
				}
			})
		}
		workers.Wait()
		if next[0] == nil || next[2] == nil {
			return false
		}
		dName := encodedStringDelta(site.Name, name)
		dRef := encodedStringDelta(oldRef, nextRef)
		shiftManifest := func(at int) int {
			v := at
			if at > site.TypeOffset {
				v += dName
			}
			if at > site.RefOffset {
				v += dRef
			}
			return v
		}
		if dName != 0 || dRef != 0 || len(data) != f.Size {
			for j := range p.Files {
				for k := range p.Files[j].Sites {
					next := &p.Files[j].Sites[k]
					next.TypeOffset = shiftManifest(next.TypeOffset)
					next.RefOffset = shiftManifest(next.RefOffset)
					if next.SpecOffset > site.SpecOffset {
						next.SpecOffset += dRef
					}
					if j == file && next.From > site.From {
						next.From += len(data) - f.Size
						next.To += len(data) - f.Size
					}
				}
			}
		}

		f.Sites[i].To += len(data) - f.Size
		f.Sites[i].Name = name
		f.Digest = sha256.Sum256(data)
		f.Size = len(data)
		p.Projected[oldRef]--
		p.Projected[nextRef]++
		p.Consumers[oldRef]--
		p.Consumers[nextRef]++
		artifacts[0].data = next[0]
		artifacts[2].data = next[2]
		return true
	}
	return false
}

// encodedStringDelta accounts for escaping in the canonical artifact encoder.
func encodedStringDelta(old, next string) int {
	a, _ := json.Marshal(old)
	b, _ := json.Marshal(next)
	return len(b) - len(a)
}

// encodeUpdatedContracts checksums both changed documents before persisting their new offsets.
func (p *contractEditPlan) encodeUpdatedContracts(manifest, openAPI []byte) ([]byte, error) {
	var hashes sync.WaitGroup
	hashes.Go(func() { p.Digests[0] = sha256.Sum256(manifest) })
	p.Digests[2] = sha256.Sum256(openAPI)
	hashes.Wait()
	data, ok := encodeContractEdits(p)
	if !ok {
		return nil, errIndexCacheInputsChanged
	}
	return data, nil
}

// refreshCachedContracts verifies the source generation and each staged artifact under its publication lock.
func refreshCachedContracts(ctx context.Context, root string, opts IndexOptions, planPath, embedCandidate string) (summary BuildResult, hit bool, err error) {
	// A cold build has no prior generation to lock or hash.
	if _, statErr := os.Stat(planPath); statErr != nil {
		return
	}
	artifacts := []encodedJSONArtifact{{path: opts.OutPath}, {path: opts.DiagnosticsPath}, {path: opts.OpenAPIPath}, {path: planPath}}
	if embedCandidate != "" {
		artifacts = append(artifacts, encodedJSONArtifact{path: embedCandidate})
	}
	if err = validateEncodedJSONArtifactPaths(artifacts); err != nil {
		return
	}
	lock, e := AcquireArtifactPublicationLock(ctx, opts.OutPath, opts.DiagnosticsPath, opts.OpenAPIPath, planPath, embedCandidate)
	if e != nil {
		return BuildResult{}, false, e
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	// Decode the plan under the same lock as its artifacts. Hashing the large
	// documents can proceed while the plan identifies the likely source edit.
	var reads sync.WaitGroup
	var sums [3][sha256.Size]byte
	for i := range sums {
		reads.Go(func() {
			if data, ok := readEditBytes(artifacts[i].path); ok {
				artifacts[i].data = data
				sums[i] = sha256.Sum256(data)
			}
		})
	}
	plan := readContractEdits(planPath)
	if plan == nil {
		reads.Wait()
		return
	}
	at, data := plan.predictContractEdit(root)
	reads.Wait()
	for i, sum := range sums {
		if artifacts[i].data == nil || sum != plan.Digests[i] {
			return
		}
	}
	validate := func(ctx context.Context) error {
		var hints indexCacheScanHints
		hints.editEnvironment = plan.Environment
		hints.files = make([]indexCacheFileDigest, len(plan.Files))
		for i, f := range plan.Files {
			hints.files[i] = indexCacheFileDigest{path: f.Path, sum: f.Digest, metadata: indexCacheSourceMetadata{imports: f.Imports, embedPatterns: f.EmbedPatterns, valid: f.MetadataValid}}
		}
		inputs, covered, err := indexCacheInputHashesWithPrevious(ctx, root, opts, hints)
		cache := &indexCacheSession{ambient: inputs.ambient, dependencyIdentity: inputs.dependency, inputFiles: inputs.inputFiles, packageFiles: inputs.packageFiles}
		if err != nil {
			return err
		}
		if !covered || !plan.matchesInputs(cache) {
			return errIndexCacheInputsChanged
		}
		return nil
	}
	if at >= 0 {
		prior := [][]byte{artifacts[0].data, artifacts[1].data, artifacts[2].data}
		if !plan.applyResponseEdit(at, data, artifacts) && !plan.applySchemaEdit(at, data, artifacts) {
			return
		}
		// The documents are immutable now. Their checksums can run alongside
		// the private writes, before the transaction flushes any candidates.
		artifacts[3].encode = func() ([]byte, error) {
			return plan.encodeUpdatedContracts(artifacts[0].data, artifacts[2].data)
		}
		if embedCandidate != "" {
			artifacts[4].data = artifacts[2].data
		}
		_, err = publishJSONFromSnapshots(ctx, artifacts, prior, os.Rename, validate)
	} else {
		if err = scavengeJSONArtifactCandidates(artifacts); err == nil {
			err = validate(ctx)
		}
	}
	if err == errIndexCacheInputsChanged {
		return BuildResult{}, false, nil
	}
	if err != nil {
		return
	}
	return BuildResult{EmbedPrepared: at >= 0 && embedCandidate != "", Summary: plan.Summary, verified: [3][]byte{artifacts[0].data, artifacts[1].data, artifacts[2].data}}, true, nil
}
