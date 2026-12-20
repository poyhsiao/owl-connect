package commands

import (
	"context"
	"fmt"
	"sort"

	"go.laravel.com/console"

	"app/services"
)

// ProviderActions prints how many actions every imported metadata asset
// exposes, so ticket and spec numbers come from the catalog instead of memory.
// _reference stays the authority for what a provider defines (ADR-0009); this
// command reports what the imported metadata carries.
type ProviderActions struct{}

func (*ProviderActions) Name() string { return "providers:actions" }

func (*ProviderActions) Description() string {
	return "Print the action count of every imported provider metadata asset"
}

func (c *ProviderActions) Run(_ context.Context, out *console.Console) error {
	imported, err := services.ImportedCatalogProviders()
	if err != nil {
		return err
	}
	sort.Slice(imported, func(i, j int) bool { return imported[i].Service < imported[j].Service })

	total := 0
	for _, provider := range imported {
		total += len(provider.Actions)
		out.Line(fmt.Sprintf("%s\t%d", provider.Service, len(provider.Actions)))
	}
	out.Line(fmt.Sprintf("providers: %d; actions: %d", len(imported), total))

	return nil
}
