package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const boxheroTestCredentials = `{"apiKey":"boxhero-token"}`

func newBoxheroTestExecutor(t *testing.T, handler http.HandlerFunc) *boxheroExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBoxheroExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func boxheroExecute(executor *boxheroExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBoxheroActions(t *testing.T) {
	t.Parallel()

	var method, path, authorization string
	var query url.Values
	response := `{"items":[],"count":0}`
	executor := newBoxheroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization, query = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		_, _ = io.WriteString(w, response)
	})

	response = `{"items":[{"id":1,"name":"Widget"}],"count":1,"limit":20,"cursor":null,"has_more":false}`
	out, err := boxheroExecute(executor, "boxhero.list_items", map[string]any{
		"item_ids":     []any{float64(1), float64(2)},
		"location_ids": []any{float64(3)},
		"cursor":       float64(10),
		"limit":        float64(20),
	}, boxheroTestCredentials)
	if err != nil {
		t.Fatalf("list_items: %v", err)
	}
	if method != http.MethodGet || path != "/v1/items" || authorization != "Bearer boxhero-token" {
		t.Fatalf("request = %s %s auth=%s", method, path, authorization)
	}
	for key, want := range map[string][]string{
		"item_ids":     {"1", "2"},
		"location_ids": {"3"},
		"cursor":       {"10"},
		"limit":        {"20"},
	} {
		if got := query[key]; len(got) != len(want) {
			t.Fatalf("query[%s] = %v, want %v", key, got, want)
		}
	}
	if out.(map[string]any)["count"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}

	response = `{"item":{"id":7,"name":"Widget","sku":"W-1","barcode":"123","photo_url":null,"cost":"1.00","price":"2.00","quantity":4,"attrs":[],"quantities":[]}}`
	out, err = boxheroExecute(executor, "boxhero.get_item", map[string]any{
		"item_id":      float64(7),
		"location_ids": []any{float64(3)},
	}, boxheroTestCredentials)
	if err != nil {
		t.Fatalf("get_item: %v", err)
	}
	if path != "/v1/items/7" || query.Get("location_ids") != "3" {
		t.Fatalf("get_item request = %s %v", path, query)
	}
	if out.(map[string]any)["item"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("get_item out = %#v", out)
	}

	response = `{"items":[{"id":1,"name":"Main"}],"count":1}`
	if _, err := boxheroExecute(executor, "boxhero.list_locations", nil, boxheroTestCredentials); err != nil {
		t.Fatalf("list_locations: %v", err)
	}
	if path != "/v1/locations" {
		t.Fatalf("list_locations path = %s", path)
	}

	response = `{"item":{"id":42,"name":"Acme","mode":1,"currency_symbol":"$","memo":null}}`
	out, err = boxheroExecute(executor, "boxhero.get_team_info", nil, boxheroTestCredentials)
	if err != nil {
		t.Fatalf("get_team_info: %v", err)
	}
	if path != "/v1/team" || out.(map[string]any)["item"].(map[string]any)["id"] != float64(42) {
		t.Fatalf("get_team_info = %s %#v", path, out)
	}
}

func TestBoxheroInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBoxheroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, input := range []map[string]any{
		{},
		{"item_id": float64(-1)},
		{"item_id": float64(1.5)},
		{"item_id": "1"},
	} {
		_, err := boxheroExecute(executor, "boxhero.get_item", input, boxheroTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := boxheroExecute(executor, "boxhero.unknown", nil, boxheroTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBoxheroUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"server error", http.StatusInternalServerError, `oops`, "provider_error"},
		{"token invalid", http.StatusOK, `{"type":"/errors/tokens/invalid","title":"Token is invalid"}`, "provider_error"},
		{"not found", http.StatusNotFound, `{"type":"/errors/not-found","title":"Missing item"}`, "invalid_input"},
		{"other payload error", http.StatusOK, `{"type":"/errors/conflict","title":"Conflict"}`, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBoxheroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := boxheroExecute(executor, "boxhero.list_items", nil, boxheroTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestBoxheroUpstreamErrorsRedactSecret(t *testing.T) {
	t.Parallel()

	executor := newBoxheroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"type":"/errors/tokens/invalid","title":"invalid boxhero-token"}`)
	})
	_, err := boxheroExecute(executor, "boxhero.list_items", nil, boxheroTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "boxhero-token") {
		t.Fatalf("upstream error leaked credential: %v", err)
	}
}

func TestBoxheroCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBoxheroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "  ", "not json", `{"apiKey":"  "}`} {
		_, err := boxheroExecute(executor, "boxhero.list_items", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBoxheroQueryIdentity(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := `{"item":{"id":42,"name":"Acme","mode":1}}`
	executor := newBoxheroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	identity, err := executor.QueryIdentity(context.Background(), boxheroTestCredentials)
	if err != nil || identity != "42" {
		t.Fatalf("identity = %q, err = %v", identity, err)
	}

	status, body = http.StatusOK, `{"item":{"id":42}}`
	_, err = executor.QueryIdentity(context.Background(), boxheroTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `{"type":"/errors/tokens/invalid","title":"Token is invalid"}`
	_, err = executor.QueryIdentity(context.Background(), boxheroTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
