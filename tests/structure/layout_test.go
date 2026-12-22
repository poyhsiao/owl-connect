package structure

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const adr0013Path = "../../docs/adr/0013-services-package-boundaries.md"

// maxServicesRootGoFiles caps the root facade package. ADR-0013 §4 keeps only
// Services, New and From there; assembly may split into a few files, but a
// growing root means domain code is leaking back into the one giant package.
const maxServicesRootGoFiles = 5

// maxPackageGoFiles caps a single non-provider package. ADR-0013 §7 asks for a
// new subpackage once a responsibility no longer fits one; a package past this
// size has outgrown its one-line responsibility and needs an ADR.
const maxPackageGoFiles = 50

var (
	declaredPackageRow = regexp.MustCompile("^\\| `(services(?:/[^`]+)?)`")
	providerDomainRow  = regexp.MustCompile("^\\| `providers/(\\w+)`（\\d+） \\|")
)

func readADR0013(t *testing.T) string {
	t.Helper()

	raw, err := os.ReadFile(adr0013Path)
	if err != nil {
		t.Fatalf("read ADR-0013: %v", err)
	}

	return string(raw)
}

// declaredPackages parses the §2 package table, the single authority for which
// packages may exist under services/.
func declaredPackages(t *testing.T) map[string]bool {
	t.Helper()

	packages := make(map[string]bool)
	for _, line := range strings.Split(readADR0013(t), "\n") {
		match := declaredPackageRow.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		packages[match[1]] = true
	}
	if !packages["services"] {
		t.Fatal("ADR-0013 §2 table parsed to no packages")
	}

	return packages
}

// declaredProviderDomains parses the §2.1 mapping table.
func declaredProviderDomains(t *testing.T) map[string]bool {
	t.Helper()

	domains := make(map[string]bool)
	for _, line := range strings.Split(readADR0013(t), "\n") {
		match := providerDomainRow.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		domains[match[1]] = true
	}
	if len(domains) == 0 {
		t.Fatal("ADR-0013 §2.1 table parsed to no provider subpackages")
	}

	return domains
}

func countGoFiles(t *testing.T, dir string) int {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") {
			count++
		}
	}

	return count
}

// TestServicesRootStaysAFacade enforces the root file cap from ADR-0013 §4.
func TestServicesRootStaysAFacade(t *testing.T) {
	t.Parallel()

	if count := countGoFiles(t, "../../services"); count > maxServicesRootGoFiles {
		t.Errorf("services root has %d Go files, cap is %d; move domain code into a declared subpackage (ADR-0013 §4)", count, maxServicesRootGoFiles)
	}
}

// TestServicesPackagesAreDeclared requires every package directory under
// services/ to appear in ADR-0013 §2, and every providers/<domain> directory
// in §2.1. A new package means a new table row in the same change.
func TestServicesPackagesAreDeclared(t *testing.T) {
	t.Parallel()

	packages := declaredPackages(t)
	domains := declaredProviderDomains(t)

	err := filepath.WalkDir("../../services", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			return nil
		}
		if entry.Name() == "testdata" {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel("../../services", path)
		if err != nil {
			return err
		}
		pkg := "services"
		if rel != "." {
			pkg += "/" + filepath.ToSlash(rel)
		}

		if strings.HasPrefix(pkg, "services/providers/") {
			domain := strings.TrimPrefix(pkg, "services/providers/")
			if strings.Contains(domain, "/") {
				t.Errorf("%s is nested below a provider subpackage; ADR-0013 §2.1 has one level", pkg)
			} else if domain == "providertest" {
				// Test-only helpers for provider tests, not a provider domain.
			} else if !domains[domain] {
				t.Errorf("%s is not a provider subpackage in the ADR-0013 §2.1 table", pkg)
			}

			return nil
		}
		if !packages[pkg] {
			t.Errorf("%s is not declared in the ADR-0013 §2 package table", pkg)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestServicesPackagesStayFocused caps non-provider packages so the old
// single-package layout cannot regrow under a declared name. Provider
// subpackages are governed by the §2.1 table instead.
func TestServicesPackagesStayFocused(t *testing.T) {
	t.Parallel()

	err := filepath.WalkDir("../../services", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			return nil
		}
		if entry.Name() == "testdata" {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel("../../services", path)
		if err != nil {
			return err
		}
		if rel != "." && strings.HasPrefix(filepath.ToSlash(rel), "providers/") && rel != "providers" {
			return filepath.SkipDir
		}
		if count := countGoFiles(t, path); count > maxPackageGoFiles {
			t.Errorf("%s has %d Go files, cap is %d; open a subpackage per ADR-0013 §7", path, count, maxPackageGoFiles)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
