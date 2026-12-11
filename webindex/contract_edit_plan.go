package webindex

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"go/token"
	"sort"

	"golang.org/x/tools/go/packages"
)

// contractEditPlan records source, type and projection evidence for independently verifiable edits.
type contractEditPlan struct {
	Environment *editEnvironment
	Scopes      []map[string]string
	Ambient     string
	Dependency  string
	Files       []contractEditFile
	Controls    [32]byte
	Consumers   map[string]int
	Projected   map[string]int
	Summary     Summary
	Digests     [3][sha256.Size]byte
}

// contractEditFile ties checked source ranges to the precise file contents and package name scope.
type contractEditFile struct {
	Imports, EmbedPatterns []string
	MetadataValid          bool
	Schema                 *schemaEditPlan
	Path                   string
	Digest                 [32]byte
	Size                   int
	Sites                  []responseEditSite
}

// responseEditSite records three independently verified JSON string locations for a checked source expression.
type responseEditSite struct {
	From, To                          int
	Name                              string
	Scope                             int
	targets                           map[string]string
	TypeOffset, RefOffset, SpecOffset int
}

// captureContractEdits records the checked sites whose output can be updated by a subsequent build.
func captureContractEdits(cache *indexCacheSession, loaded []*packages.Package, m Manifest, doc OpenAPIDocument, artifacts []encodedJSONArtifact) *contractEditPlan {
	if cache == nil || len(m.Diagnostics) != 0 || len(artifacts) != 3 || len(cache.options.OpenAPI.Operations) != 0 {
		return nil
	}
	g := sessionGeneration{manifest: m, document: doc, artifacts: artifacts}
	g.indexResponseSites(cache.root, loaded)

	manifest, spec := artifacts[0].data, artifacts[2].data
	operations := canonicalObjectSpans(manifest, 4)
	paths := canonicalObjectSpans(spec, 6)
	plan := &contractEditPlan{Environment: captureEditEnvironment(cache.goEnvironment), Dependency: cache.dependencyIdentity, Ambient: cache.ambient, Controls: responseControlDigest(cache.inputFiles), Consumers: g.consumers, Projected: g.projectedConsumers}
	plan.Summary = Summary{Operations: len(m.Operations), Schemas: len(m.Schemas), Diagnostics: len(m.Diagnostics)}
	for i, a := range artifacts {
		plan.Digests[i] = sha256.Sum256(a.data)
	}
	shared := captureSchemaEdits(cache, loaded, &g)
	scopeIDs := map[string]int{}
	for _, file := range cache.packageFiles {
		f := contractEditFile{Imports: file.metadata.imports, EmbedPatterns: file.metadata.embedPatterns, MetadataValid: file.metadata.valid, Schema: shared[file.path], Path: file.path, Digest: file.sum, Size: len(file.data)}
		for _, s := range g.sites[file.path] {
			op := m.Operations[s.operation]
			keys := openAPIProjectionCandidates([]Operation{op})
			if len(keys) != 1 {
				continue
			}
			projected, ok := doc.Paths[keys[0].Path][keys[0].Method]
			if !ok {
				continue
			}
			a, ok := checkedContractSpan(manifest, operations, op, "    ")
			if !ok {
				continue
			}
			b, ok := checkedContractSpan(spec, paths, projected, "      ")
			if !ok {
				continue
			}
			site, ok := captureResponseEditSite(g.schemas, s, op, projected, manifest[a.Start:a.End], spec[b.Start:b.End])
			if !ok {
				continue
			}
			identity, _ := json.Marshal(site.targets)
			id, ok := scopeIDs[string(identity)]
			if !ok {
				id = len(plan.Scopes)
				scopeIDs[string(identity)] = id
				plan.Scopes = append(plan.Scopes, site.targets)
			}
			site.Scope = id
			site.targets = nil
			site.TypeOffset += a.Start
			site.RefOffset += a.Start
			site.SpecOffset += b.Start
			f.Sites = append(f.Sites, site)
		}
		plan.Files = append(plan.Files, f)
	}
	// Response offsets count from the start and shared components count from the end.
	// Keep the two sets disjoint before accepting edits that shift their byte positions.
	mEnd, sEnd := 0, 0
	for _, f := range plan.Files {
		for _, site := range f.Sites {
			mEnd = max(mEnd, site.TypeOffset, site.RefOffset)
			sEnd = max(sEnd, site.SpecOffset)
		}
	}
	for i := range plan.Files {
		c := plan.Files[i].Schema
		if c != nil && (len(manifest)-c.Manifest.Tail-c.Manifest.Size <= mEnd || len(spec)-c.OpenAPI.Tail-c.OpenAPI.Size <= sEnd) {
			plan.Files[i].Schema = nil
		}
	}
	return plan
}

// responseControlDigest includes the presence and bytes of module, environment and route composition files.
func responseControlDigest(files []indexCacheInputFile) [32]byte {
	h := sha256.New()
	for _, f := range files {
		writeIndexCacheInputFileState(h, f)
	}
	return [32]byte(h.Sum(nil))
}

// captureResponseEditSite proves that the projected delta consists solely of the three saved JSON strings.
func captureResponseEditSite(schemas map[string]Schema, s responseSite, op Operation, projected OpenAPIOp, manifest, spec []byte) (responseEditSite, bool) {
	ref := responseReference(op.Outputs.Responses[s.response])
	if ref == "" || len(directResponseReferences(projected)) != 1 {
		return responseEditSite{}, false
	}
	typeOffset := uniqueJSONStringOffset(manifest, s.name)
	refOffset := uniqueJSONStringOffset(manifest, ref)
	specOffset := uniqueJSONStringOffset(spec, ref)
	if typeOffset < 0 || refOffset < 0 || specOffset < 0 {
		return responseEditSite{}, false
	}
	targets := map[string]string{}
	for _, name := range s.pkg.Types.Scope().Names() {
		schema, ok := schemas[s.pkg.PkgPath+"."+name]
		if !ok || !s.accepts(name) {
			continue
		}
		targets[name] = "#/components/schemas/" + schema.Name
	}
	if len(targets) < 2 || targets[s.name] != ref {
		return responseEditSite{}, false
	}

	// Check the saved locations against both encoders. Coincidental text matches never qualify.
	const marker = "ForjIndexReplacementProbe"
	response := op.Outputs.Responses[s.response]
	response.TypeName = marker
	response.Schema = map[string]any{"$ref": "#/components/schemas/" + marker}
	op.Outputs.Responses = append([]ResponseShape(nil), op.Outputs.Responses...)
	op.Outputs.Responses[s.response] = response
	projected.Responses = toOpenAPIResponses(op.Outputs)
	nextM, err := json.MarshalIndent(op, "    ", "  ")
	if err != nil {
		return responseEditSite{}, false
	}
	nextS, err := json.MarshalIndent(projected, "      ", "  ")
	if err != nil {
		return responseEditSite{}, false
	}
	patched, ok := spliceContractStrings(manifest, []contractStringEdit{{typeOffset, s.name, marker}, {refOffset, ref, "#/components/schemas/" + marker}})
	if !ok || !bytes.Equal(nextM, patched) {
		return responseEditSite{}, false
	}
	patched, ok = spliceContractStrings(spec, []contractStringEdit{{specOffset, ref, "#/components/schemas/" + marker}})
	if !ok || !bytes.Equal(nextS, patched) {
		return responseEditSite{}, false
	}
	return responseEditSite{From: s.from, To: s.to, Name: s.name, targets: targets, TypeOffset: typeOffset, RefOffset: refOffset, SpecOffset: specOffset}, true
}

// uniqueJSONStringOffset rejects repeated tokens even when their current text is identical.
func uniqueJSONStringOffset(data []byte, value string) int {
	token, _ := json.Marshal(value)
	at := bytes.Index(data, token)
	if at < 0 || bytes.Contains(data[at+len(token):], token) {
		return -1
	}
	return at
}

// contractStringEdit replaces one complete encoded string at a previously verified offset.
type contractStringEdit struct {
	offset    int
	old, next string
}

// spliceContractStrings preserves every byte outside the changed JSON tokens.
func spliceContractStrings(data []byte, edits []contractStringEdit) ([]byte, bool) {
	sort.Slice(edits, func(i, j int) bool { return edits[i].offset < edits[j].offset })
	var buf bytes.Buffer
	buf.Grow(len(data) + 128)
	end := 0
	for _, edit := range edits {
		before, _ := json.Marshal(edit.old)
		if edit.offset < end || edit.offset > len(data) || !bytes.HasPrefix(data[edit.offset:], before) {
			return nil, false
		}
		after, _ := json.Marshal(edit.next)
		buf.Write(data[end:edit.offset])
		buf.Write(after)
		end = edit.offset + len(before)
	}
	buf.Write(data[end:])
	return buf.Bytes(), true
}

// editedName reconstructs the previous source digest around a checked token without storing application source.
func (s responseEditSite) editedName(file *contractEditFile, data []byte) (string, bool) {
	if s.From < 0 || s.To != s.From+len(s.Name) || s.To > file.Size || s.From > len(data) {
		return "", false
	}
	end := s.To + len(data) - file.Size
	if end <= s.From || end > len(data) {
		return "", false
	}
	name := string(data[s.From:end])
	if name == s.Name || !token.IsIdentifier(name) {
		return "", false
	}
	h := sha256.New()
	h.Write(data[:s.From])
	h.Write([]byte(s.Name))
	h.Write(data[end:])
	return name, [32]byte(h.Sum(nil)) == file.Digest
}
