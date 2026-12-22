package commands

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"go.laravel.com/console"

	"app/services"
	"app/services/catalog"
)

// ProviderReadiness cross-checks the readiness document, the public catalog
// and imported metadata. Imported providers stay unpublished until ready.
type ProviderReadiness struct {
	backlog bool
}

func (*ProviderReadiness) Name() string { return "providers:readiness" }

func (*ProviderReadiness) Description() string {
	return "Check provider readiness against the public catalog"
}

func (c *ProviderReadiness) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&c.backlog, "backlog", false, "print the provider backlog document instead")
}

func (c *ProviderReadiness) Run(ctx context.Context, out *console.Console) error {
	doc, err := os.ReadFile("docs/provider-readiness.md")
	if err != nil {
		return fmt.Errorf("read readiness document: %w", err)
	}
	text := string(doc)
	if c.backlog {
		backlog, err := RenderProviderBacklog(text)
		if err != nil {
			return err
		}
		out.Line(strings.TrimRight(backlog, "\n"))

		return nil
	}
	if err := checkReadinessOrder(text); err != nil {
		return err
	}

	public := services.From(ctx).Catalog.Providers()
	publicServices := make(map[string]bool, len(public))
	for _, provider := range public {
		publicServices[provider.Service] = true
		if !readyInDoc(text, provider.Service) {
			return fmt.Errorf("public provider %s is not marked ready in docs/provider-readiness.md", provider.Service)
		}
	}

	imported, err := catalog.ImportedCatalogProviders()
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

// checkReadinessOrder keeps each readiness table sorted by service id. Rows are
// appended by hand, and an out-of-place row is invisible to readyInDoc. The
// built-in example and mail providers are exempt because they do not come from
// imported catalog metadata, though they sit in alphabetical order too.
func checkReadinessOrder(doc string) error {
	builtins := map[string]bool{"example": true, "mail": true}
	var previous string
	var table []string
	check := func() error {
		for _, service := range table {
			if previous != "" && previous > service {
				return fmt.Errorf("docs/provider-readiness.md: %s is listed after %s; keep rows sorted by service id", service, previous)
			}
			previous = service
		}
		table = nil
		previous = ""
		return nil
	}
	for _, line := range strings.Split(doc, "\n") {
		service, ok := readinessRowService(line)
		if !ok {
			if err := check(); err != nil {
				return err
			}
			continue
		}
		if !builtins[service] {
			table = append(table, service)
		}
	}

	return check()
}

// readinessRowService reads the service cell of one readiness table row.
func readinessRowService(line string) (string, bool) {
	cells := strings.Split(strings.TrimSpace(line), "|")
	if len(cells) < 4 {
		return "", false
	}
	cell := strings.TrimSpace(cells[2])
	if len(cell) < 3 || cell[0] != '`' || cell[len(cell)-1] != '`' {
		return "", false
	}
	service := cell[1 : len(cell)-1]
	if strings.ContainsAny(service, " `") {
		return "", false
	}

	return service, true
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
