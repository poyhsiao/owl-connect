package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKenjoExecutorActions(t *testing.T) {
	t.Parallel()
	const key = "kenjo-api-key"
	const token = "kenjo-derived-token"
	var paths []string
	status := http.StatusOK
	body := `{"token":"Bearer ` + token + `"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		paths = append(paths, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("authorization")+" "+string(raw))
		w.WriteHeader(status)
		if r.URL.Path == "/auth/login" {
			_, _ = io.WriteString(w, `{"token":"Bearer `+token+`"}`)
			return
		}
		_, _ = io.WriteString(w, body)
	})

	executor := NewKenjoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	body = `[{"id":1,"name":"ACME"}]`
	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kenjo.list_companies",
		Credentials: credentials,
		Input:       map[string]any{"name": "ACME"},
	})
	if err != nil {
		t.Fatalf("list_companies: %v", err)
	}
	if record := out.(map[string]any); len(record["items"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if paths[0] != `POST /auth/login  {"apiKey":"`+key+`"}` {
		t.Fatalf("login = %q", paths[0])
	}
	if paths[1] != "GET /companies?name=ACME Bearer "+token+" " {
		t.Fatalf("companies = %q", paths[1])
	}

	body = `{"id":7,"name":"Berlin"}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kenjo.get_office",
		Credentials: credentials,
		Input:       map[string]any{"id": "7"},
	})
	if err != nil {
		t.Fatalf("get_office: %v", err)
	}
	if record := out.(map[string]any); record["office"].(map[string]any)["name"] != "Berlin" {
		t.Fatalf("out = %#v", out)
	}

	body = `{"id":8,"name":"Paris"}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kenjo.create_office",
		Credentials: credentials,
		Input:       map[string]any{"name": "Paris", "companyId": "1", "calendarId": "2"},
	}); err != nil {
		t.Fatalf("create_office: %v", err)
	}
	if !strings.Contains(paths[len(paths)-1], `POST /offices Bearer `+token) ||
		!strings.Contains(paths[len(paths)-1], `"companyId":"1"`) {
		t.Fatalf("create_office request = %q", paths[len(paths)-1])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kenjo.update_office",
		Credentials: credentials,
		Input:       map[string]any{"id": "8", "name": "Lyon"},
	}); err != nil {
		t.Fatalf("update_office: %v", err)
	}
	if !strings.Contains(paths[len(paths)-1], "PUT /offices/8 Bearer "+token) {
		t.Fatalf("update_office request = %q", paths[len(paths)-1])
	}

	body = ""
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kenjo.delete_office",
		Credentials: credentials,
		Input:       map[string]any{"id": "8"},
	})
	if err != nil {
		t.Fatalf("delete_office: %v", err)
	}
	if record := out.(map[string]any); record["deleted"] != true {
		t.Fatalf("out = %#v", out)
	}

	for _, input := range []map[string]any{
		nil,
		{"id": ".."},
		{"name": "Missing"},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID:    "kenjo.create_office",
			Credentials: credentials,
			Input:       input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kenjo.list_offices", Credentials: "not-json"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kenjo.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kenjo.list_offices", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad `+key+` / `+token+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kenjo.list_offices", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && (strings.Contains(err.Error(), key) || strings.Contains(err.Error(), token)) {
		t.Fatalf("secret leaked: %v", err)
	}
}
