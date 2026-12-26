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

func TestKlipfolioExecutorAssets(t *testing.T) {
	t.Parallel()
	const key = "klipfolio-secret-456"
	var requests []string
	status := http.StatusOK
	body := `{"clients":[{"id":"c1","name":"Acme"}],"data":[{"id":"c2","name":"Beta"}]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("kf-api-key"))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKlipfolioExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klipfolio.list_clients",
		Credentials: credentials,
		Input:       map[string]any{"offset": float64(1), "limit": float64(5)},
	})
	if err != nil {
		t.Fatalf("list_clients: %v", err)
	}
	record := out.(map[string]any)
	if clients := record["clients"].([]any); len(clients) != 1 || clients[0].(map[string]any)["name"] != "Acme" {
		t.Fatalf("out = %#v", out)
	}
	if requests[0] != "GET /clients?limit=5&offset=1 "+key {
		t.Fatalf("list_clients request = %q", requests[0])
	}

	for _, action := range []string{
		"klipfolio.list_dashboards", "klipfolio.list_klips", "klipfolio.list_data_sources",
	} {
		if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Credentials: credentials}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if requests[1] != "GET /dashboards "+key || requests[2] != "GET /klips "+key || requests[3] != "GET /datasources "+key {
		t.Fatalf("list requests = %#v", requests)
	}

	body = `{"client":{"id":"c1","name":"Acme"}}`
	for _, tc := range []struct{ action, path, field string }{
		{"klipfolio.get_client", "/clients/c1", "client"},
		{"klipfolio.get_dashboard", "/dashboards/c1", "dashboard"},
		{"klipfolio.get_klip", "/klips/c1", "klip"},
		{"klipfolio.get_data_source", "/datasources/c1", "data_source"},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: credentials,
			Input:       map[string]any{"id": "c1"},
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if record := out.(map[string]any); record[tc.field] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
		last := requests[len(requests)-1]
		if last != "GET "+tc.path+" "+key {
			t.Fatalf("%s request = %q", tc.action, last)
		}
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klipfolio.get_client", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klipfolio.list_clients", Credentials: `{"apiKey":"` + key + `"}`, Input: map[string]any{"limit": float64(0)}})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klipfolio.list_clients", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klipfolio.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klipfolio.list_clients", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klipfolio.list_clients", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
