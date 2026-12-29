package feature_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/model"
)

type runLogItem struct {
	ID            string           `json:"id"`
	Service       string           `json:"service"`
	ActionID      string           `json:"actionId"`
	Caller        string           `json:"caller"`
	OK            bool             `json:"ok"`
	ErrorCode     string           `json:"errorCode,omitempty"`
	Policy        *json.RawMessage `json:"policy,omitempty"`
	DurationMs    *int             `json:"durationMs"`
	InputSummary  *string          `json:"inputSummary"`
	OutputSummary *string          `json:"outputSummary"`
}

type runLogPage struct {
	Items      []runLogItem `json:"items"`
	NextCursor string       `json:"nextCursor"`
}

func TestRuntimeRunLogAPIFilterPaginationDetailAndIsolation(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	other := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{
		Name:           "agent",
		AllowedActions: []string{"example.*"},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	auth := client.WithToken(plain)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	auth.PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{"hello": "run-log"}}).AssertStatus(200)
	auth.PostJSON("/v1/actions/trello.add_card_attachment_url", map[string]any{"input": map[string]any{}}).AssertStatus(403)

	// MCP caller produces a second successful run with the same action.
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"execute_action","arguments":{"actionId":"example.echo","input":{"hello":"mcp"}}}}`
	mcpPost(t, client, "/mcp", call, plain)

	_, foreignPlain, err := runtime.IssueRuntimeToken(client.Context(), other.ID, runtime.IssueRuntimeTokenInput{Name: "foreign"})
	if err != nil {
		t.Fatalf("issue foreign: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = other.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	client.WithToken(foreignPlain).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{"secret": "other-workspace"}}).AssertStatus(200)

	var first runLogPage
	page := auth.GetJSON("/api/runs?limit=2")
	page.AssertStatus(200)
	if err := json.Unmarshal([]byte(page.Body), &first); err != nil {
		t.Fatalf("decode runs: %v", err)
	}
	if len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("runs page = %s, want 2 items and a cursor", page.Body)
	}
	var second runLogPage
	next := auth.GetJSON("/api/runs?limit=2&cursor=" + first.NextCursor)
	next.AssertStatus(200)
	if err := json.Unmarshal([]byte(next.Body), &second); err != nil {
		t.Fatalf("decode next runs: %v", err)
	}
	if len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("next runs page = %s, want 1 final item", next.Body)
	}
	for _, item := range append(first.Items, second.Items...) {
		if strings.Contains(item.ID, "other") || item.Service == "" || item.ActionID == "" {
			t.Fatalf("unexpected run item = %+v", item)
		}
	}

	filtered := auth.GetJSON("/api/runs?caller=mcp&ok=true&actionId=example.echo&service=example")
	filtered.AssertStatus(200)
	var mcpRuns runLogPage
	if err := json.Unmarshal([]byte(filtered.Body), &mcpRuns); err != nil {
		t.Fatalf("decode filtered: %v", err)
	}
	if len(mcpRuns.Items) != 1 || mcpRuns.Items[0].Caller != "mcp" || !mcpRuns.Items[0].OK {
		t.Fatalf("filtered runs = %s, want one mcp success", filtered.Body)
	}
	if mcpRuns.Items[0].InputSummary == nil || mcpRuns.Items[0].OutputSummary == nil {
		t.Fatalf("filtered run missing summaries: %+v", mcpRuns.Items[0])
	}

	denied := auth.GetJSON("/api/runs?ok=false")
	denied.AssertStatus(200)
	var deniedRuns runLogPage
	if err := json.Unmarshal([]byte(denied.Body), &deniedRuns); err != nil {
		t.Fatalf("decode denied: %v", err)
	}
	if len(deniedRuns.Items) != 1 || deniedRuns.Items[0].Policy == nil || !strings.Contains(string(*deniedRuns.Items[0].Policy), "action_not_allowed") {
		t.Fatalf("denied runs = %s, want policy decision evidence", denied.Body)
	}

	detail := auth.GetJSON("/api/runs/" + deniedRuns.Items[0].ID)
	detail.AssertStatus(200)
	if !strings.Contains(detail.Body, "checks") || !strings.Contains(detail.Body, "action_not_allowed") {
		t.Fatalf("run detail = %s, want policy checks", detail.Body)
	}

	foreignRuns, err := model.Query[models.Run]().Scope(models.RunForWorkspace(other.ID)).Get(client.Context())
	if err != nil || len(foreignRuns) == 0 {
		t.Fatalf("foreign runs: %v %v", foreignRuns, err)
	}
	auth.GetJSON("/api/runs/" + strconv.FormatInt(foreignRuns[0].ID, 10)).AssertStatus(404)
	auth.GetJSON("/api/runs/999999").AssertStatus(404)

	// A proxy denial records structured token-grant evidence instead of allowed:true.
	auth.PostJSON("/v1/proxy/example", map[string]any{"endpoint": "/", "method": "GET"}).AssertStatus(403)
	deniedProxy := auth.GetJSON("/api/runs?ok=false&service=example")
	deniedProxy.AssertStatus(200)
	if !strings.Contains(deniedProxy.Body, "proxy_not_allowed") || !strings.Contains(deniedProxy.Body, `"allowed":false`) {
		t.Fatalf("denied proxy runs = %s, want proxy_not_allowed evidence", deniedProxy.Body)
	}

	auth.GetJSON("/api/runs?limit=0").AssertStatus(400)
	auth.GetJSON("/api/runs?limit=101").AssertStatus(400)
	auth.GetJSON("/api/runs?caller=invalid").AssertStatus(400)
	auth.GetJSON("/api/runs?ok=maybe").AssertStatus(400)
	auth.GetJSON("/api/runs?cursor=invalid").AssertStatus(400)
	client.GetJSON("/api/runs").AssertStatus(http.StatusUnauthorized)
}
