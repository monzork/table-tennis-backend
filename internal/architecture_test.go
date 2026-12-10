// Package internal_test holds the checks that apply to every layer.
package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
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

// TestMigrationScriptsPair checks every cmd/migrations/NNN_*.sql has a
// cmd/migrate_NNN.go runner and vice versa. Numbers are not contiguous (085,
// 055 and 043 jumps were never used or were removed), which is fine: only
// pairing is enforced, never contiguity.
func TestMigrationScriptsPair(t *testing.T) {
	// SQL files predating the migrate_NNN.go convention (applied by hand);
	// 043 has SQL only. Do not add to this list: new migrations need both files.
	sqlOnly := map[string]bool{
		"001": true, "002": true, "003": true, "004": true, "005": true,
		"006": true, "007": true, "008": true, "009": true, "043": true,
	}
	// Go-only scripts: inline-SQL migrations that never had a .sql file.
	goOnly := map[string]bool{}
	for _, n := range []string{"012", "013", "014", "015", "016", "017", "018", "019", "020", "021", "022", "023", "026", "027", "028", "029", "030", "039"} {
		goOnly[n] = true
	}

	sqls, _ := filepath.Glob("../cmd/migrations/[0-9][0-9][0-9]_*.sql")
	gos, _ := filepath.Glob("../cmd/migrate_[0-9][0-9][0-9].go")
	if len(sqls) == 0 || len(gos) == 0 {
		t.Fatalf("found %d sql and %d go migration files; glob is wrong", len(sqls), len(gos))
	}
	sqlN, goN := map[string]bool{}, map[string]bool{}
	for _, p := range sqls {
		sqlN[filepath.Base(p)[:3]] = true
	}
	for _, p := range gos {
		goN[strings.TrimSuffix(filepath.Base(p), ".go")[len("migrate_"):]] = true
	}
	for n := range sqlN {
		if !goN[n] && !sqlOnly[n] {
			t.Errorf("migration %s has SQL but no cmd/migrate_%s.go", n, n)
		}
	}
	for n := range goN {
		if !sqlN[n] && !goOnly[n] {
			t.Errorf("cmd/migrate_%s.go has no cmd/migrations/%s_*.sql", n, n)
		}
	}
}

// TestInitSQLHasSchemaMigrations keeps the fresh-install baseline in step with
// cmd/internal/migrate, which depends on the schema_migrations table.
func TestInitSQLHasSchemaMigrations(t *testing.T) {
	b, err := os.ReadFile("../cmd/migrations/postgresql_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "schema_migrations") {
		t.Error("postgresql_init.sql must create schema_migrations")
	}
}
