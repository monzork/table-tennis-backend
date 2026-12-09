// Package internal_test holds the checks that apply to every layer.
package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestLayers keeps dependencies pointing inwards: domain knows nothing of the
// layers around it, application only knows the domain, and neither the HTTP
// layer nor infrastructure reaches into the other. cmd/server wires them.
func TestLayers(t *testing.T) {
	const module = "table-tennis-backend/internal/"
	forbidden := map[string][]string{
		"domain":         {"application", "infrastructure", "interfaces"},
		"application":    {"infrastructure", "interfaces"},
		"interfaces":     {"infrastructure"},
		"infrastructure": {"application", "interfaces"},
	}
	// Third-party code allowed in the inner layers: nothing that talks to the
	// outside world.
	allowed := map[string]bool{"golang.org/x/sync/errgroup": true}

	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		layer := strings.Split(filepath.ToSlash(path), "/")[0]
		for _, spec := range file.Imports {
			imported, _ := strconv.Unquote(spec.Path.Value)
			if inner, ok := strings.CutPrefix(imported, module); ok {
				for _, bad := range forbidden[layer] {
					if strings.Split(inner, "/")[0] == bad {
						t.Errorf("%s: %s must not import %s", path, layer, inner)
					}
				}
				continue
			}
			thirdParty := strings.Contains(strings.Split(imported, "/")[0], ".")
			if thirdParty && !allowed[imported] && (layer == "domain" || layer == "application") {
				t.Errorf("%s: %s must not depend on %s", path, layer, imported)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestDomainImportAliases keeps the two look-alike domain packages apart: the
// child competition (domain/event, application/event) is always `eventdomain` /
// `appevent` (or plain `event`) and the parent umbrella (domain/tournament,
// application/tournament) is always `tournamentdomain` / `apptournament` (or
// plain `tournament`), so a name tells you which one you are holding.
func TestDomainImportAliases(t *testing.T) {
	const module = "table-tennis-backend/internal/"
	allowed := map[string][]string{
		module + "domain/event":           {"eventdomain", "event"},
		module + "domain/tournament":      {"tournamentdomain", "tournament"},
		module + "application/event":      {"appevent", "event"},
		module + "application/tournament": {"apptournament", "tournament"},
	}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			imported, _ := strconv.Unquote(spec.Path.Value)
			names, ok := allowed[imported]
			if !ok || spec.Name == nil {
				continue
			}
			if !slices.Contains(names, spec.Name.Name) {
				t.Errorf("%s: import %s as %s, want one of %v", path, imported, spec.Name.Name, names)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
