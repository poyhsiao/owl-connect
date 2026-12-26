package feature

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"app/services/catalog"
	"app/services/contract"
	"app/services/providers/devtools"
)

func TestCatalogImportKeepsUnmigratedProvidersPrivate(t *testing.T) {
	imported, err := catalog.ImportedCatalogProviders()
	if err != nil {
		t.Fatalf("ImportedCatalogProviders() error = %v", err)
	}
	if len(imported) == 0 {
		t.Fatal("expected embedded generated provider assets")
	}

	cat := catalog.DefaultCatalog()
	public := cat.Providers()
	publicServices := make(map[string]bool, len(public))
	for _, provider := range public {
		publicServices[provider.Service] = true
	}
	for _, provider := range imported {
		if provider.Executor != nil || provider.TriggerExecutor != nil || provider.Proxy != nil {
			t.Fatalf("imported provider %s has an executor attached", provider.Service)
		}
		if len(provider.Actions) == 0 {
			t.Fatalf("imported provider %s has no actions", provider.Service)
		}
		if publicServices[provider.Service] {
			ready, _ := cat.Provider(provider.Service)
			if ready.Executor == nil {
				t.Fatalf("imported provider %s is public without an executor", provider.Service)
			}
		}
	}
	// Only providers with a migrated executor are public; every other
	// imported provider stays private until its ticket migrates it.
	for _, provider := range public {
		if provider.Executor == nil {
			t.Fatalf("public provider %s has no executor", provider.Service)
		}
	}
}

func TestCatalogImportPreservesSchemas(t *testing.T) {
	imported, err := catalog.ImportedCatalogProviders()
	if err != nil {
		t.Fatalf("ImportedCatalogProviders() error = %v", err)
	}
	for _, provider := range imported {
		for _, action := range provider.Actions {
			if !objectSchema(action.InputSchema) {
				t.Errorf("%s inputSchema type = %v, want object", action.ID, action.InputSchema["type"])
			}
			if !objectSchema(action.OutputSchema) && !nullableObjectSchema(action.OutputSchema) && !nullableUnknownSchema(action.OutputSchema) && !arraySchema(action.OutputSchema) {
				t.Errorf("%s outputSchema type = %v, want object or array", action.ID, action.OutputSchema["type"])
			}
		}
	}
}

// objectSchema reports whether a schema describes an object, either
// directly or as a oneOf/anyOf union whose branches are all objects.
func objectSchema(schema map[string]any) bool {
	if schema["type"] == "object" {
		return true
	}
	for _, key := range []string{"oneOf", "anyOf"} {
		branches, _ := schema[key].([]any)
		if len(branches) == 0 {
			continue
		}
		allObjects := true
		for _, branch := range branches {
			record, ok := branch.(map[string]any)
			if !ok || record["type"] != "object" {
				allObjects = false
				break
			}
		}
		if allObjects {
			return true
		}
	}

	return false
}

// arraySchema reports whether a schema describes a top-level array, such as
// the AiVOOV voice list.
func arraySchema(schema map[string]any) bool {
	return schema["type"] == "array"
}

// nullableUnknownSchema reports whether a schema is the any-or-null union an
// upstream action declares for a no-content response, such as Tailscale's
// s.nullable(s.unknown(...)).
func nullableUnknownSchema(schema map[string]any) bool {
	branches, _ := schema["anyOf"].([]any)
	if len(branches) != 2 {
		return false
	}
	hasUnknown, hasNull := false, false
	for _, branch := range branches {
		record, ok := branch.(map[string]any)
		if !ok {
			return false
		}
		switch record["type"] {
		case nil:
			hasUnknown = true
		case "null":
			hasNull = true
		default:
			return false
		}
	}

	return hasUnknown && hasNull
}

// nullableObjectSchema reports whether a schema is the object-or-null union an
// upstream action declares for an optional record, such as Hacker News
// get_item.
func nullableObjectSchema(schema map[string]any) bool {
	branches, _ := schema["anyOf"].([]any)
	if len(branches) != 2 {
		return false
	}
	hasObject, hasNull := false, false
	for _, branch := range branches {
		object, ok := branch.(map[string]any)
		if !ok {
			return false
		}
		switch object["type"] {
		case "object":
			hasObject = true
		case "null":
			hasNull = true
		default:
			return false
		}
	}

	return hasObject && hasNull
}

// BDD provider-batch-migration.feature scenario 3: Go output is compared with
// the original TypeScript fixtures at the test layer, not on the wire.
func TestQuickChartURLsMatchTypeScriptFixtures(t *testing.T) {
	executor := devtools.QuickChartExecutor{}
	tests := []struct {
		name    string
		action  string
		input   map[string]any
		wantURL string
	}{
		{
			name:   "chart",
			action: "quickchart.build_chart_url",
			input: map[string]any{
				"chart":            map[string]any{"data": map[string]any{"datasets": []any{}, "labels": []any{"A"}}, "type": "bar"},
				"width":            float64(600),
				"height":           float64(300),
				"devicePixelRatio": float64(2),
				"backgroundColor":  "#ffffff",
				"version":          "4",
				"format":           "svg",
			},
			wantURL: "https://quickchart.io/chart?chart=%7B%22data%22%3A%7B%22datasets%22%3A%5B%5D%2C%22labels%22%3A%5B%22A%22%5D%7D%2C%22type%22%3A%22bar%22%7D&width=600&height=300&devicePixelRatio=2&backgroundColor=%23ffffff&version=4&format=svg",
		},
		{
			name:   "qr",
			action: "quickchart.build_qr_url",
			input: map[string]any{
				"text":    "https://example.com/a?x=1&y=2",
				"size":    float64(320),
				"margin":  float64(1),
				"dark":    "#000000",
				"light":   "#ffffff",
				"ecLevel": "Q",
				"format":  "svg",
			},
			wantURL: "https://quickchart.io/qr?text=https%3A%2F%2Fexample.com%2Fa%3Fx%3D1%26y%3D2&size=320&margin=1&dark=%23000000&light=%23ffffff&ecLevel=Q&format=svg",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tt.action, Input: tt.input})
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			want := map[string]any{"url": tt.wantURL}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Execute() = %v, want %v", got, want)
			}
		})
	}
}

// BDD provider-batch-migration.feature scenario 2: no Provider executor runs
// the original TypeScript through a subprocess or a JS engine.
func TestRuntimeDoesNotShellOutToTypeScript(t *testing.T) {
	roots := []string{"../../services", "../../handlers", "../../commands", "../../models", "../../jobs", "../../routes"}
	// Match whole words and actual launch points: provider domain terms such as
	// Elasticsearch's "node" or Youzan's node_kdt_id do not bridge to a Node
	// runtime, and launching one is already caught by the exec/syscall patterns.
	forbidden := []string{
		`\bexec\.(?:Command|CommandContext|LookPath)\b`,
		`\bsyscall\.Exec\b`,
		`\bos\.StartProcess\b`,
		`\bgoja\b`,
		`\botto\b`,
		`\bts-node\b`,
	}
	patterns := make([]*regexp.Regexp, len(forbidden))
	for i, needle := range forbidden {
		patterns[i] = regexp.MustCompile(needle)
	}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for i, pattern := range patterns {
				if pattern.Match(raw) {
					t.Errorf("%s contains runtime TypeScript bridge %q", path, forbidden[i])
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("WalkDir(%s) error = %v", root, err)
		}
	}
}
