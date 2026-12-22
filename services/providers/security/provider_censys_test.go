package security

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestCensysExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var paths []string
	var queries []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		paths = append(paths, r.URL.EscapedPath())
		queries = append(queries, r.URL.RawQuery)
		_, _ = io.WriteString(w, `{"result":{"resource":{"id":"asset-1","name":"example"}}}`)
	})

	executor := NewCensysExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v3"

	calls := []struct {
		action string
		input  map[string]any
		field  string
	}{
		{action: "censys.get_host", input: map[string]any{"host_id": "1.2.3.4", "at_time": "2026-01-01"}, field: "host"},
		{action: "censys.get_certificate", input: map[string]any{"certificate_id": "cert/1"}, field: "certificate"},
		{action: "censys.get_web_property", input: map[string]any{"webproperty_id": "wp-1"}, field: "webProperty"},
	}
	for _, tc := range calls {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: `{"apiKey":"secret"}`,
			Input:       tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		asset := out.(map[string]any)[tc.field].(map[string]any)
		if asset["id"] != "asset-1" {
			t.Fatalf("asset = %#v", asset)
		}
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if paths[0] != "/v3/global/asset/host/1.2.3.4" || queries[0] != "at_time=2026-01-01" {
		t.Fatalf("path = %q, query = %q", paths[0], queries[0])
	}
	if paths[1] != "/v3/global/asset/certificate/cert%2F1" {
		t.Fatalf("path = %q", paths[1])
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "censys.get_host",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "censys.get_host"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "censys.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"no such asset"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL+"/v3"
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "censys.get_host",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"host_id": "1.2.3.4"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	rateServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow"}`)
	})
	executor.client, executor.baseURL = rateServer.Client(), rateServer.URL+"/v3"
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "censys.get_host",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"host_id": "1.2.3.4"},
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}
