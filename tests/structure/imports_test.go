// Package structure holds repository-wide structural ratchets. Each test
// encodes a rule from an ADR so the rule fails loudly when code drifts.
package structure

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const servicesModule = "app/services"

// servicesLayer returns the ADR-0013 §3 level of a services package. Higher
// layers may import lower ones. ok is false for packages outside the matrix
// (app/models, standard library, third-party modules).
func servicesLayer(pkg string) (level int, ok bool) {
	switch {
	case pkg == servicesModule:
		return 6, true
	case pkg == servicesModule+"/mcp", pkg == servicesModule+"/triggers":
		return 5, true
	case pkg == servicesModule+"/runtime", pkg == servicesModule+"/saas":
		return 4, true
	case pkg == servicesModule+"/catalog":
		return 3, true
	case pkg == servicesModule+"/providers",
		pkg == servicesModule+"/connections",
		strings.HasPrefix(pkg, servicesModule+"/providers/"):
		return 2, true
	case pkg == servicesModule+"/workspace",
		pkg == servicesModule+"/files",
		pkg == servicesModule+"/runs",
		pkg == servicesModule+"/mail",
		pkg == servicesModule+"/credentials":
		return 1, true
	case pkg == servicesModule+"/contract":
		return 0, true
	}

	return 0, false
}

func isProviderDomain(pkg string) bool {
	return strings.HasPrefix(pkg, servicesModule+"/providers/")
}

// importAllowed enforces ADR-0013 §3: dependencies point downwards, a
// subpackage never imports the root facade, and the only same-layer import is
// providers/<domain> → providers.
func importAllowed(from, to string) error {
	if from == to {
		return nil
	}
	fromLevel, fromOK := servicesLayer(from)
	toLevel, toOK := servicesLayer(to)
	if !fromOK || !toOK {
		return nil
	}
	if from == servicesModule {
		return nil
	}
	if to == servicesModule {
		return fmt.Errorf("%s imports the root facade %s", from, to)
	}
	if toLevel > fromLevel {
		return fmt.Errorf("%s (layer %d) imports %s (layer %d)", from, fromLevel, to, toLevel)
	}
	if toLevel == fromLevel && !(isProviderDomain(from) && to == servicesModule+"/providers") &&
		!((from == servicesModule+"/providers" || isProviderDomain(from)) && to == servicesModule+"/providers/providertest") {
		return fmt.Errorf("%s imports same-layer %s", from, to)
	}

	return nil
}

// TestServiceImportDirections parses every Go file under services/ and checks
// each import against the ADR-0013 §3 matrix. It also rejects calls to the
// services.From service locator outside the root package.
func TestServiceImportDirections(t *testing.T) {
	t.Parallel()

	repoRoot := filepath.Join("..", "..")
	servicesRoot := filepath.Join(repoRoot, "services")
	fset := token.NewFileSet()

	err := filepath.WalkDir(servicesRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		rel, err := filepath.Rel(repoRoot, filepath.Dir(path))
		if err != nil {
			return err
		}
		from := "app/" + filepath.ToSlash(rel)

		rootAliases := map[string]bool{}
		for _, spec := range file.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("%s: import path: %w", path, err)
			}
			if imported != servicesModule {
				if strings.HasPrefix(imported, servicesModule) {
					if err := importAllowed(from, imported); err != nil {
						t.Errorf("%s: %v", path, err)
					}
				}
				continue
			}
			if from != servicesModule {
				t.Errorf("%s: %s imports the root facade %s", path, from, servicesModule)
			}
			alias := "services"
			if spec.Name != nil {
				alias = spec.Name.Name
			}
			rootAliases[alias] = true
		}

		if from == servicesModule {
			return nil
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				if ident, ok := fn.X.(*ast.Ident); ok && fn.Sel.Name == "From" && rootAliases[ident.Name] {
					t.Errorf("%s:%d: %s calls services.From; inject the dependency instead", path, fset.Position(call.Pos()).Line, from)
				}
			case *ast.Ident:
				if fn.Name == "From" && rootAliases["."] {
					t.Errorf("%s:%d: %s calls services.From; inject the dependency instead", path, fset.Position(call.Pos()).Line, from)
				}
			}

			return true
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestImportDirectionMatrix pins the matrix itself, so a mistake in
// servicesLayer cannot silently make the ratchet permissive.
func TestImportDirectionMatrix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		from, to string
		allowed  bool
	}{
		{servicesModule, servicesModule + "/runtime", true},
		{servicesModule + "/runtime", servicesModule + "/catalog", true},
		{servicesModule + "/runtime", servicesModule + "/files", true},
		{servicesModule + "/catalog", servicesModule + "/files", true},
		{servicesModule + "/catalog", servicesModule + "/mail", true},
		{servicesModule + "/saas", servicesModule + "/connections", true},
		{servicesModule + "/triggers", servicesModule + "/runtime", true},
		{servicesModule + "/mcp", servicesModule + "/runs", true},
		{servicesModule + "/providers", servicesModule + "/credentials", true},
		{servicesModule + "/providers/ai", servicesModule + "/providers", true},
		{servicesModule + "/providers/ai", servicesModule + "/providers/providertest", true},
		{servicesModule + "/providers", servicesModule + "/providers/providertest", true},
		{servicesModule + "/mail", servicesModule + "/providers/providertest", false},
		{servicesModule + "/connections", servicesModule + "/contract", true},
		{servicesModule + "/runs", servicesModule + "/contract", true},
		{servicesModule + "/contract", "app/models", true},

		{servicesModule + "/catalog", servicesModule + "/runtime", false},
		{servicesModule + "/files", servicesModule + "/catalog", false},
		{servicesModule + "/providers", servicesModule + "/providers/ai", false},
		{servicesModule + "/providers/ai", servicesModule + "/providers/comms", false},
		{servicesModule + "/providers", servicesModule + "/catalog", false},
		{servicesModule + "/runtime", servicesModule + "/triggers", false},
		{servicesModule + "/runtime", servicesModule, false},
		{servicesModule + "/runs", servicesModule + "/connections", false},
		{servicesModule + "/connections", servicesModule + "/providers", false},
		{servicesModule + "/contract", servicesModule + "/files", false},
	}

	for _, tc := range cases {
		err := importAllowed(tc.from, tc.to)
		if tc.allowed && err != nil {
			t.Errorf("expected %s → %s allowed, got %v", tc.from, tc.to, err)
		}
		if !tc.allowed && err == nil {
			t.Errorf("expected %s → %s forbidden", tc.from, tc.to)
		}
	}
}
