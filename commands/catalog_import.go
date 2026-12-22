package commands

import (
	"context"
	"flag"
	"fmt"
	"os"

	"go.laravel.com/console"

	"app/services/catalog"
)

// CatalogImport validates generated provider metadata. It never attaches an
// executor and never changes provider readiness.
type CatalogImport struct {
	file string
}

func (*CatalogImport) Name() string { return "catalog:import" }

func (*CatalogImport) Description() string {
	return "Validate generated provider catalog metadata"
}

func (c *CatalogImport) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.file, "file", "", "validate one generated apps/<service>.json file")
}

func (c *CatalogImport) Run(_ context.Context, out *console.Console) error {
	if c.file != "" {
		raw, err := os.ReadFile(c.file)
		if err != nil {
			return fmt.Errorf("read %s: %w", c.file, err)
		}
		provider, err := catalog.ParseImportedCatalogProvider(raw)
		if err != nil {
			return fmt.Errorf("validate %s: %w", c.file, err)
		}
		out.Line(fmt.Sprintf("Validated %s: %d actions, %d triggers, metadata only", provider.Service, len(provider.Actions), len(provider.Triggers)))
		return nil
	}

	providers, err := catalog.ImportedCatalogProviders()
	if err != nil {
		return err
	}
	out.Line(fmt.Sprintf("Imported catalog assets: %d (metadata only)", len(providers)))
	for _, provider := range providers {
		out.Line(fmt.Sprintf("  %s: %d actions, %d triggers, not published until ready", provider.Service, len(provider.Actions), len(provider.Triggers)))
	}
	out.Line("Executors and readiness are unchanged; see providers:readiness.")
	return nil
}
