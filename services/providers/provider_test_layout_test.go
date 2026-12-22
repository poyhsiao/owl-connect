package providers_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"app/services/catalog"
)

// executorTestedElsewhere names the providers whose executor tests do not live
// in providers/<domain>/provider_<service>_test.go, with the file that covers
// them instead. Paths are relative to services/providers.
var executorTestedElsewhere = map[string]string{
	"example": "../runtime/runtime_policy_test.go",
	"mail":    "../mail/mail_test.go",
}

var providerDomainRow = regexp.MustCompile("^\\| `providers/(\\w+)`（\\d+） \\| ([^|]+) \\|")

// providerDomains parses the ADR-0013 §2.1 mapping table, the single authority
// for which subpackage owns a provider. New providers must add a row there.
func providerDomains(t *testing.T) map[string]string {
	t.Helper()

	raw, err := os.ReadFile("../../docs/adr/0013-services-package-boundaries.md")
	if err != nil {
		t.Fatalf("read ADR-0013: %v", err)
	}
	domains := make(map[string]string)
	for _, line := range strings.Split(string(raw), "\n") {
		match := providerDomainRow.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		for _, name := range strings.Split(match[2], ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if _, duplicate := domains[name]; duplicate {
				t.Fatalf("provider %s is listed in more than one subpackage", name)
			}
			domains[name] = match[1]
		}
	}
	if len(domains) == 0 {
		t.Fatal("ADR-0013 §2.1 table parsed to no providers")
	}

	return domains
}

func TestEveryProviderHasItsOwnTestFile(t *testing.T) {
	t.Parallel()

	domains := providerDomains(t)
	for _, provider := range catalog.DefaultCatalog().Providers() {
		if where, exempt := executorTestedElsewhere[provider.Service]; exempt {
			if _, err := os.Stat(where); err != nil {
				t.Errorf("provider %s is exempt for %s, which no longer exists", provider.Service, where)
			}
			continue
		}

		domain, ok := domains[provider.Service]
		if !ok {
			t.Errorf("provider %s is not listed in the ADR-0013 §2.1 table", provider.Service)
			continue
		}

		file := filepath.Join(domain, "provider_"+provider.Service+"_test.go")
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

func TestProviderFilesMatchADRTable(t *testing.T) {
	t.Parallel()

	domains := providerDomains(t)
	subpackages, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read providers: %v", err)
	}

	seen := make(map[string]string)
	for _, entry := range subpackages {
		if !entry.IsDir() {
			continue
		}
		domain := entry.Name()
		files, err := os.ReadDir(domain)
		if err != nil {
			t.Fatalf("read providers/%s: %v", domain, err)
		}
		for _, file := range files {
			name := file.Name()
			if file.IsDir() || !strings.HasPrefix(name, "provider_") || !strings.HasSuffix(name, ".go") {
				continue
			}
			service := strings.TrimSuffix(strings.TrimPrefix(name, "provider_"), ".go")
			isTest := strings.HasSuffix(service, "_test")
			service = strings.TrimSuffix(service, "_test")

			want, listed := domains[service]
			if !listed {
				if !isTest {
					t.Errorf("providers/%s/%s is not a provider in the ADR-0013 §2.1 table", domain, name)
					continue
				}
				// Extra tests (defillama_dimensions, elasticsearch_proxy, ...)
				// belong to the subpackage of the provider they extend.
				for provider, providerDomain := range domains {
					if strings.HasPrefix(service, provider+"_") {
						want, listed = providerDomain, true
						break
					}
				}
				if !listed {
					t.Errorf("providers/%s/%s does not extend a provider in the ADR-0013 §2.1 table", domain, name)
					continue
				}
			}
			if want != domain {
				t.Errorf("providers/%s/%s belongs to providers/%s per ADR-0013 §2.1", domain, name, want)
			}
			if !isTest {
				if previous, duplicate := seen[service]; duplicate {
					t.Errorf("provider %s has files in both providers/%s and providers/%s", service, previous, domain)
				}
				seen[service] = domain
			}
		}
	}

	for service, domain := range domains {
		if _, ok := seen[service]; !ok {
			t.Errorf("provider %s is in the ADR-0013 §2.1 table but has no file in providers/%s", service, domain)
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
