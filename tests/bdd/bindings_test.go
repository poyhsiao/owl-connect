package bdd_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// This test is a ratchet: every Scenario must either be referenced by a Go
// test (its name, or a `// BDD <feature> scenarios N-M` comment) or be listed
// with a reason in bindings.tsv. New Scenarios therefore cannot land silently
// unbound, and bindings.tsv can only shrink as tests are added.
//
// Regenerate the baseline when intentionally adding unbound Scenarios:
//   UPDATE_BDD_BASELINE=1 go test ./tests/bdd -run TestEveryScenarioIsBoundOrBaselined

var (
	scenarioLine = regexp.MustCompile(`^\s*Scenario(?: Outline)?:\s*(.+?)\s*$`)
	bindingLine  = regexp.MustCompile(`BDD\s+([A-Za-z0-9._-]+\.feature)\s+scenarios?\s+([0-9,\s-]+)`)
)

type scenarioKey struct {
	feature  string
	scenario string
}

func (k scenarioKey) String() string { return k.feature + ": " + k.scenario }

func TestEveryScenarioIsBoundOrBaselined(t *testing.T) {
	files, err := filepath.Glob("features/*.feature")
	if err != nil || len(files) == 0 {
		t.Fatalf("no feature files: %v", err)
	}
	baseline := readBaseline(t)
	sources := readGoTests(t)
	update := os.Getenv("UPDATE_BDD_BASELINE") == "1"

	var unreferenced []scenarioKey
	seen := make(map[scenarioKey]bool)
	for _, file := range files {
		feature := filepath.Base(file)
		names := scenariosIn(t, file)
		indices := referencedIndices(sources, feature)
		for i, name := range names {
			key := scenarioKey{feature: feature, scenario: name}
			if seen[key] {
				t.Errorf("duplicate scenario name %q in %s", name, feature)
			}
			seen[key] = true

			referenced := indices[i+1] || strings.Contains(sources, name)
			reason, baselined := baseline[key]
			switch {
			case update && !referenced:
				if baselined && strings.TrimSpace(reason) != "" {
					unreferenced = append(unreferenced, key)
					continue
				}
				unreferenced = append(unreferenced, key)
			case baselined && !referenced:
				if strings.TrimSpace(reason) == "" {
					t.Errorf("%s: baseline entry needs a reason", key)
				}
			case baselined && referenced:
				t.Errorf("%s: scenario is now referenced by a test; delete its bindings.tsv entry", key)
			case !baselined && !referenced:
				t.Errorf("%s: no test binding found; add a test reference (the scenario name, or a `// BDD %s scenarios N` comment) or a reasoned entry in tests/bdd/bindings.tsv", key, feature)
			}
		}
	}
	for key := range baseline {
		if !seen[key] {
			t.Errorf("stale bindings.tsv entry: %s", key)
		}
	}

	if update {
		writeBaseline(t, unreferenced)
		t.Logf("rewrote bindings.tsv with %d unverified scenario(s)", len(unreferenced))
	}
}

func scenariosIn(t *testing.T, file string) []string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	var names []string
	for _, line := range strings.Split(string(data), "\n") {
		if m := scenarioLine.FindStringSubmatch(line); m != nil {
			names = append(names, strings.TrimSpace(m[1]))
		}
	}

	return names
}

// referencedIndices maps a 1-based Scenario index to the `// BDD <feature>
// scenarios N-M` comments found in the Go test sources.
func referencedIndices(sources, feature string) map[int]bool {
	out := make(map[int]bool)
	for _, m := range bindingLine.FindAllStringSubmatch(sources, -1) {
		if m[1] != feature {
			continue
		}
		for _, part := range strings.Split(m[2], ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if lo, hi, ok := strings.Cut(part, "-"); ok {
				start, _ := strconv.Atoi(strings.TrimSpace(lo))
				end, _ := strconv.Atoi(strings.TrimSpace(hi))
				for i := start; i <= end; i++ {
					out[i] = true
				}
				continue
			}
			if n, err := strconv.Atoi(part); err == nil {
				out[n] = true
			}
		}
	}

	return out
}

func readGoTests(t *testing.T) string {
	t.Helper()
	skip := map[string]bool{
		".git": true, ".agents": true, ".claude": true, ".codex": true,
		".cursor": true, "_reference": true, "node_modules": true,
		"public": true, "storage": true,
	}
	var sources strings.Builder
	err := filepath.WalkDir(filepath.Join("..", ".."), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != filepath.Join("..", "..") && (skip[entry.Name()] || strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sources.Write(data)
		sources.WriteByte('\n')

		return nil
	})
	if err != nil {
		t.Fatalf("walk test sources: %v", err)
	}

	return sources.String()
}

func readBaseline(t *testing.T) map[scenarioKey]string {
	t.Helper()
	out := make(map[scenarioKey]string)
	data, err := os.ReadFile("bindings.tsv")
	if err != nil {
		if os.IsNotExist(err) {
			return out
		}
		t.Fatalf("read bindings.tsv: %v", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 3 {
			t.Fatalf("bindings.tsv line needs 3 tab-separated fields: %q", line)
		}
		out[scenarioKey{feature: fields[0], scenario: fields[1]}] = fields[2]
	}

	return out
}

func writeBaseline(t *testing.T, keys []scenarioKey) {
	t.Helper()
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
	var out strings.Builder
	out.WriteString("# BDD scenarios without an explicit test binding.\n")
	out.WriteString("# feature file\tscenario\twhy it is unbound (design check, deferred ticket, backlog)\n")
	for _, key := range keys {
		out.WriteString(key.feature + "\t" + key.scenario + "\tunverified binding: add a test reference or bind explicitly\n")
	}
	if err := os.WriteFile("bindings.tsv", []byte(out.String()), 0o644); err != nil {
		t.Fatalf("write bindings.tsv: %v", err)
	}
}
