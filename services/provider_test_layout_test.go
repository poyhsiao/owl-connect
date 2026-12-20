package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// executorTestedElsewhere names the providers whose executor tests do not live
// in provider_<service>_test.go, with the file that covers them instead.
// Every published provider keeps its own file otherwise, so parallel provider
// tickets never conflict on a shared append-only test file.
var executorTestedElsewhere = map[string]string{
	"example": "runtime_policy_test.go",
	"mail":    "mail/mail_test.go",
}

func TestEveryProviderHasItsOwnTestFile(t *testing.T) {
	t.Parallel()
	for _, provider := range DefaultCatalog().Providers() {
		if where, exempt := executorTestedElsewhere[provider.Service]; exempt {
			if _, err := os.Stat(where); err != nil {
				t.Errorf("provider %s is exempt for %s, which no longer exists", provider.Service, where)
			}
			continue
		}

		file := "provider_" + provider.Service + "_test.go"
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Errorf("provider %s has no parseable %s: %v", provider.Service, file, err)
			continue
		}
		if topLevelTestCount(parsed) == 0 {
			t.Errorf("%s declares no Test functions", file)
		}
	}
}

func topLevelTestCount(file *ast.File) int {
	count := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
			count++
		}
	}
	return count
}
