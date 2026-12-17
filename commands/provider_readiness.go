package commands

import (
	"context"
	"fmt"
	"os"
	"strings"

	"go.laravel.com/console"

	"app/services"
)

// ProviderReadiness cross-checks the readiness document, the public catalog
// and imported metadata. Imported providers stay unpublished until ready.
type ProviderReadiness struct{}

func (*ProviderReadiness) Name() string { return "providers:readiness" }

func (*ProviderReadiness) Description() string {
	return "Check provider readiness against the public catalog"
}

func (c *ProviderReadiness) Run(_ context.Context, out *console.Console) error {
	doc, err := os.ReadFile("docs/provider-readiness.md")
	if err != nil {
		return fmt.Errorf("read readiness document: %w", err)
	}
	text := string(doc)

	public := services.DefaultCatalog().Providers()
	publicServices := make(map[string]bool, len(public))
	for _, provider := range public {
		publicServices[provider.Service] = true
		if !readyInDoc(text, provider.Service) {
			return fmt.Errorf("public provider %s is not marked ready in docs/provider-readiness.md", provider.Service)
		}
	}

	imported, err := services.ImportedCatalogProviders()
	if err != nil {
		return err
	}
	readyImported := 0
	for _, provider := range imported {
		ready := readyInDoc(text, provider.Service)
		published := publicServices[provider.Service]
		if ready != published {
			return fmt.Errorf("provider %s readiness and publication disagree", provider.Service)
		}
		if ready {
			readyImported++
		}
	}

	out.Line(fmt.Sprintf("Public providers: %d; imported assets: %d; ready imported: %d", len(public), len(imported), readyImported))
	return nil
}

func readyInDoc(doc, service string) bool {
	needle := "`" + service + "`"
	for _, line := range strings.Split(doc, "\n") {
		if strings.Contains(line, needle) && strings.Contains(line, "| ready |") {
			return true
		}
	}
	return false
}
