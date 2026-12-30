package feature_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/catalog"
	"app/services/contract"
	"app/services/runtime"
	"app/tests"
)

type inputValidationSpyExecutor struct {
	calls int
}

func (e *inputValidationSpyExecutor) Execute(_ context.Context, _ contract.ExecuteRequest) (any, error) {
	e.calls++
	return map[string]any{"ok": true}, nil
}

// BDD runtime-api.feature scenarios 6
func TestRuntimeValidatesActionInputBeforeExecutor(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	spy := &inputValidationSpyExecutor{}
	svc := services.From(client.Context())
	original := svc.Runtime.Catalog
	svc.Runtime.Catalog = catalog.NewCatalog(&contract.Provider{
		Service: "example",
		Actions: []contract.ActionDefinition{{
			ID:      "example.echo",
			Service: "example",
			Name:    "echo",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"message": map[string]any{"type": "string", "minLength": 1},
				},
				"required": []any{"message"},
			},
		}},
		Executor: spy,
	})
	t.Cleanup(func() { svc.Runtime.Catalog = original })

	for _, tc := range []struct {
		name  string
		input map[string]any
	}{
		{"missing required field", map[string]any{}},
		{"wrong field type", map[string]any{"message": 123}},
		{"violates minLength", map[string]any{"message": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{"input": tc.input})
			resp.AssertStatus(400)
			var body struct {
				ErrorCode string `json:"errorCode"`
				Data      any    `json:"data"`
			}
			if err := json.Unmarshal([]byte(resp.Body), &body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if body.ErrorCode != "invalid_input" {
				t.Fatalf("errorCode = %q, want invalid_input (body %s)", body.ErrorCode, resp.Body)
			}
			details, _ := json.Marshal(body.Data)
			if !strings.Contains(string(details), "message") {
				t.Fatalf("data = %s, want field details mentioning message", details)
			}
			if spy.calls != 0 {
				t.Fatalf("executor called %d times for invalid input", spy.calls)
			}
		})
	}

	ok := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{"message": "hello"}})
	ok.AssertStatus(200)
	if spy.calls != 1 {
		t.Fatalf("executor called %d times for valid input, want 1", spy.calls)
	}
}
