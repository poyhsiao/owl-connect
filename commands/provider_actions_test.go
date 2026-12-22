package commands

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/console"

	"app/services/catalog"
)

func TestProviderActionsListsEveryImportedProvider(t *testing.T) {
	imported, err := catalog.ImportedCatalogProviders()
	if err != nil {
		t.Fatalf("ImportedCatalogProviders: %v", err)
	}

	var stdout, stderr bytes.Buffer
	out := console.New(strings.NewReader(""), &stdout, &stderr)
	if err := (&ProviderActions{}).Run(context.Background(), out); err != nil {
		t.Fatalf("Run: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != len(imported)+1 {
		t.Fatalf("got %d lines, want %d (one per provider plus a total)", len(lines), len(imported)+1)
	}

	total := 0
	previous := ""
	for i, provider := range imported {
		total += len(provider.Actions)
		want := fmt.Sprintf("%s\t%d", provider.Service, len(provider.Actions))
		if lines[i] != want {
			t.Errorf("line %d = %q, want %q", i, lines[i], want)
		}
		if provider.Service <= previous {
			t.Errorf("providers not sorted: %q after %q", provider.Service, previous)
		}
		previous = provider.Service
	}

	wantTotal := fmt.Sprintf("providers: %d; actions: %d", len(imported), total)
	if lines[len(lines)-1] != wantTotal {
		t.Errorf("total line = %q, want %q", lines[len(lines)-1], wantTotal)
	}
}
