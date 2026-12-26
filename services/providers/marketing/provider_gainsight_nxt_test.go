package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func gainsightNxtTestExecutor(t *testing.T, handler http.HandlerFunc) *gainsightNxtExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGainsightNxtExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGainsightNxtActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gainsight-secret","baseUrl":"https://example.gainsight.com"}`

	t.Run("insert companies", func(t *testing.T) {
		t.Parallel()
		var gotMethod, gotPath, gotKey, gotBody string
		executor := gainsightNxtTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("Accesskey")
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"result":true,"requestId":"req-1","data":{"count":1,"records":[{"gsid":"1","Name":"Acme"}],"errors":null}}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "gainsight_nxt.insert_companies",
			Credentials: credentials,
			Input:       map[string]any{"records": []any{map[string]any{"Name": "Acme"}}, "lookups": []any{"Company_Name"}},
		})
		if err != nil {
			t.Fatalf("insert_companies: %v", err)
		}
		if gotMethod != http.MethodPost || gotPath != "/v1/data/objects/Company" || gotKey != "gainsight-secret" {
			t.Fatalf("upstream request = %s %s key=%q", gotMethod, gotPath, gotKey)
		}
		if !strings.Contains(gotBody, `"lookups":["Company_Name"]`) || !strings.Contains(gotBody, `"records":[{"Name":"Acme"}]`) {
			t.Fatalf("upstream body = %s", gotBody)
		}
		result, ok := out.(map[string]any)
		if !ok || result["result"] != true || result["requestId"] != "req-1" {
			t.Fatalf("output = %#v", out)
		}
		data, _ := result["data"].(map[string]any)
		if data["count"] != float64(1) || len(data["records"].([]any)) != 1 {
			t.Fatalf("data = %#v", data)
		}
	})

	t.Run("update companies", func(t *testing.T) {
		t.Parallel()
		var keys string
		executor := gainsightNxtTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPut || r.URL.Path != "/v1/data/objects/Company" {
				t.Errorf("upstream request = %s %s", r.Method, r.URL.Path)
			}
			keys = r.URL.Query().Get("keys")
			_, _ = w.Write([]byte(`{"result":true,"requestId":"req-2","data":{"count":1,"records":[]}}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "gainsight_nxt.update_companies",
			Credentials: credentials,
			Input:       map[string]any{"keys": []any{"gsid", " name "}, "records": []any{map[string]any{"gsid": "1"}}},
		})
		if err != nil {
			t.Fatalf("update_companies: %v", err)
		}
		if keys != "gsid,name" {
			t.Fatalf("keys = %q, want gsid,name", keys)
		}
		result := out.(map[string]any)
		if result["result"] != true {
			t.Fatalf("output = %#v", out)
		}
	})

	t.Run("query companies", func(t *testing.T) {
		t.Parallel()
		var gotBody string
		executor := gainsightNxtTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/v1/data/objects/query/Company" {
				t.Errorf("upstream request = %s %s", r.Method, r.URL.Path)
			}
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"result":true,"requestId":"req-3","data":[{"gsid":"1"}]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "gainsight_nxt.query_companies",
			Credentials: credentials,
			Input: map[string]any{
				"select": []any{"gsid", "Name"},
				"where": map[string]any{
					"expression": "AND",
					"conditions": []any{map[string]any{"name": " Name ", "alias": "C", "operator": "EQ", "value": "Acme"}},
				},
				"limit": float64(10),
			},
		})
		if err != nil {
			t.Fatalf("query_companies: %v", err)
		}
		if !strings.Contains(gotBody, `"select":["gsid","Name"]`) || !strings.Contains(gotBody, `"name":"Name"`) || !strings.Contains(gotBody, `"limit":10`) {
			t.Fatalf("upstream body = %s", gotBody)
		}
		result := out.(map[string]any)
		records, _ := result["records"].([]any)
		if len(records) != 1 {
			t.Fatalf("records = %#v", records)
		}
	})

	t.Run("delete company escapes path segment", func(t *testing.T) {
		t.Parallel()
		var gotPath, rawPath string
		executor := gainsightNxtTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, rawPath = r.URL.Path, r.URL.EscapedPath()
			_, _ = w.Write([]byte(`{"result":true,"requestId":"req-4","data":"deleted"}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "gainsight_nxt.delete_company",
			Credentials: credentials,
			Input:       map[string]any{"gsid": "a/b?x=1"},
		})
		if err != nil {
			t.Fatalf("delete_company: %v", err)
		}
		if gotPath != "/v1/data/objects/Company/a/b?x=1" && rawPath != "/v1/data/objects/Company/a%2Fb%3Fx%3D1" {
			t.Fatalf("path = %q rawPath = %q", gotPath, rawPath)
		}
		result := out.(map[string]any)
		if result["result"] != true || result["data"] != "deleted" {
			t.Fatalf("output = %#v", out)
		}
	})
}

func TestGainsightNxtErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gainsight-secret","baseUrl":"https://example.gainsight.com"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGainsightNxtExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"gainsight_nxt.insert_companies", map[string]any{}},
			{"gainsight_nxt.update_companies", map[string]any{"records": []any{}}},
			{"gainsight_nxt.query_companies", map[string]any{}},
			{"gainsight_nxt.delete_company", map[string]any{"gsid": "   "}},
			{"gainsight_nxt.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "gainsight_nxt.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGainsightNxtExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`, `{"apiKey":"k"}`, `{"apiKey":"k","baseUrl":"http://internal"}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "gainsight_nxt.delete_company", Credentials: cred, Input: map[string]any{"gsid": "1"},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := gainsightNxtTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"errorDesc":"slow down gainsight-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gainsight_nxt.delete_company", Credentials: credentials, Input: map[string]any{"gsid": "1"},
		})
		if err == nil || strings.Contains(err.Error(), "gainsight-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := gainsightNxtTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"errorDesc":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gainsight_nxt.delete_company", Credentials: credentials, Input: map[string]any{"gsid": "1"},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

		failed := gainsightNxtTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"result":false,"errorDesc":"rejected"}`))
		})
		_, err = failed.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gainsight_nxt.delete_company", Credentials: credentials, Input: map[string]any{"gsid": "1"},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
