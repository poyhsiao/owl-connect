package commands

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"app/services/catalog"
)

func TestBacklogDocumentIsCurrent(t *testing.T) {
	readiness, err := os.ReadFile("../docs/provider-readiness.md")
	if err != nil {
		t.Fatal(err)
	}
	document, err := os.ReadFile("../docs/catalog-import-backlog.md")
	if err != nil {
		t.Fatal(err)
	}
	want, err := RenderProviderBacklog(string(readiness))
	if err != nil {
		t.Fatal(err)
	}
	if string(document) != want {
		t.Fatal("docs/catalog-import-backlog.md is stale; regenerate with `go run . providers:backlog > docs/catalog-import-backlog.md`")
	}
}

func TestRenderProviderBacklogClassifiesProviders(t *testing.T) {
	manifest, err := catalog.ProviderManifest()
	if err != nil {
		t.Fatal(err)
	}
	doc := "| Abstract | `abstract` | api_key | ready | `abstract.validate_email` |\n" +
		"| DocSend to PDF | `docsend_2_pdf` | no_auth | blocked | `docsend_2_pdf.convert` |\n" +
		"| Example | `example` | no_auth | ready | `example.echo` |"
	got, err := RenderProviderBacklog(doc)
	if err != nil {
		t.Fatal(err)
	}
	summary := fmt.Sprintf("Upstream providers: %d; ready: 1; pending: %d; blocked: 1.", len(manifest), len(manifest)-2)
	if !strings.Contains(got, summary) {
		t.Fatalf("summary %q missing from:\n%s", summary, got)
	}
	for _, want := range []string{
		"## Ready (1)",
		"| Abstract | `abstract` | api_key | 1 | 0 |",
		"## Blocked (1)",
		"| `docsend_2_pdf` | no_auth |",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q missing from:\n%s", want, got)
		}
	}
	if strings.Contains(got, "`example`") {
		t.Fatal("builtin providers are not part of the upstream backlog")
	}
}

func TestRenderProviderBacklogClassifiesTriggers(t *testing.T) {
	doc := "| Sentry | `sentry` | oauth2 | ready | `sentry.get_issue` | `sentry.on_issue_alert` |\n" +
		"| Slack | `slack` | oauth2 | ready | `slack.post_message` | — |"
	got, err := RenderProviderBacklog(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Upstream triggers: 36; ready: 1; pending: 35.",
		"| `sentry` | `sentry.on_issue_alert` | integration | ready |",
		"| `slack` | `slack.on_message_posted` | poll | pending |",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q missing from:\n%s", want, got)
		}
	}
}

func TestRenderProviderBacklogRejectsUnknownService(t *testing.T) {
	_, err := RenderProviderBacklog("| Ghost | `not_in_manifest` | api_key | ready | `not_in_manifest.run` |")
	if err == nil || !strings.Contains(err.Error(), "not in the provider manifest") {
		t.Fatalf("err = %v, want unknown-service error", err)
	}
}

func TestRenderProviderBacklogRequiresBuiltinsReady(t *testing.T) {
	_, err := RenderProviderBacklog("| Example | `example` | no_auth | metadata only | `example.echo` |")
	if err == nil || !strings.Contains(err.Error(), "builtin provider example must be ready") {
		t.Fatalf("err = %v, want builtin-ready error", err)
	}
}
