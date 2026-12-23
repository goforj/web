package webindex

import (
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// loadProviders follows only controller imports mounted in this App.
func (s *routeScope) loadProviders(ctx context.Context, fset *token.FileSet, opts IndexOptions, overlay map[string][]byte) ([]*parsedFile, error) {
	var paths []string
	for _, provider := range s.providers {
		path := provider.ImportPath
		if path == "" || path == s.modulePath || strings.HasPrefix(path, s.modulePath+"/") {
			continue
		}
		if !opts.DiscoverProviders && !slices.Contains(opts.ProviderPackages, path) {
			continue
		}
		if !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return nil, nil
	}
	pkgs, err := packages.Load(&packages.Config{
		Context:    ctx,
		Dir:        s.root,
		Mode:       packages.NeedName | packages.NeedFiles,
		BuildFlags: sourceBuildFlags(opts.BuildTags),
		Overlay:    overlay,
	}, paths...)
	if err != nil {
		return nil, err
	}
	s.external = make(map[string]string)
	var files []*parsedFile
	for _, pkg := range pkgs {
		if !slices.Contains(paths, pkg.PkgPath) {
			continue
		}
		if len(pkg.Errors) > 0 {
			return nil, fmt.Errorf("load route provider %s: %s", pkg.PkgPath, pkg.Errors[0])
		}
		for _, path := range pkg.GoFiles {
			var source any
			if data, ok := overlay[path]; ok {
				source = data
			}
			file, err := parser.ParseFile(fset, path, source, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			s.external[path] = pkg.PkgPath
			files = append(files, &parsedFile{Path: path, PackageName: file.Name.Name, File: file})
		}
	}
	return files, nil
}
