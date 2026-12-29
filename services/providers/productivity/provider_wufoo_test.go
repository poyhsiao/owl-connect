package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wufooTestCredentials = `{"apiKey":"wufoo-secret","values":{"subdomain":"sample"}}`

func newWufooTestExecutor(t *testing.T, handler http.HandlerFunc) *wufooExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWufooExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWufooActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotPath, gotQuery, gotBody string
	executor := newWufooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath, gotQuery = r.Header.Get("Authorization"), r.URL.Path, r.URL.RawQuery
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			gotBody = r.Form.Encode()
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/forms.json":
			_, _ = w.Write([]byte(`{"Forms":[{"Hash":"abc"}]}`))
		case r.URL.Path == "/forms/abc.json":
			_, _ = w.Write([]byte(`{"Forms":[{"Hash":"abc","Name":"Form"}]}`))
		case r.URL.Path == "/forms/abc/fields.json":
			_, _ = w.Write([]byte(`{"Fields":[{"ID":"Field1"}]}`))
		case r.URL.Path == "/forms/abc/entries.json" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"Entries":[{"EntryId":"1"}]}`))
		case r.URL.Path == "/forms/abc/entries.json" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"Success":"1","EntryId":"7"}`))
		case r.URL.Path == "/forms/abc/entries/count.json":
			_, _ = w.Write([]byte(`{"EntryCount":"3"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	checks := []struct {
		action, path, query, body string
		input                     map[string]any
		wantKey                   string
		wantValue                 any
	}{
		{"wufoo.list_forms", "/forms.json", "limit=2", "", map[string]any{"limit": float64(2)}, "forms", "array"},
		{"wufoo.get_form", "/forms/abc.json", "includeTodayCount=true", "", map[string]any{"formIdentifier": "abc", "includeTodayCount": true}, "form", "map"},
		{"wufoo.list_form_fields", "/forms/abc/fields.json", "system=true", "", map[string]any{"formIdentifier": "abc", "includeSystemFields": true}, "fields", "array"},
		{"wufoo.list_entries", "/forms/abc/entries.json", "Filter1=Field1+Contains+x&match=AND", "", map[string]any{"formIdentifier": "abc", "filters": []any{map[string]any{"fieldId": "Field1", "operator": "Contains", "value": "x"}}}, "entries", "array"},
		{"wufoo.count_entries", "/forms/abc/entries/count.json", "Filter1=Field1+Contains+x&match=AND", "", map[string]any{"formIdentifier": "abc", "filters": []any{map[string]any{"fieldId": "Field1", "operator": "Contains", "value": "x"}}}, "count", float64(3)},
		{"wufoo.submit_entry", "/forms/abc/entries.json", "", "Field1=value", map[string]any{"formIdentifier": "abc", "fields": map[string]any{"Field1": "value"}}, "entryId", float64(7)},
	}
	for _, check := range checks {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: check.action, Credentials: wufooTestCredentials, Input: check.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", check.action, err)
		}
		if gotPath != check.path || gotBody != check.body || (check.query != "" && !strings.Contains(gotQuery, check.query)) {
			t.Fatalf("%s: path=%s query=%s body=%s", check.action, gotPath, gotQuery, gotBody)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: out=%#v", check.action, out)
		}
		switch check.wantValue {
		case "array":
			if _, ok := record[check.wantKey].([]any); !ok {
				t.Fatalf("%s: %s=%#v", check.action, check.wantKey, record[check.wantKey])
			}
		case "map":
			if _, ok := record[check.wantKey].(map[string]any); !ok {
				t.Fatalf("%s: %s=%#v", check.action, check.wantKey, record[check.wantKey])
			}
		default:
			if record[check.wantKey] != check.wantValue {
				t.Fatalf("%s: %s=%#v", check.action, check.wantKey, record[check.wantKey])
			}
		}
	}
	if gotAuth != "Basic d3Vmb28tc2VjcmV0OmZvb3Rhc3RpYw==" {
		t.Fatalf("authorization = %q", gotAuth)
	}
}

func TestWufooValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWufooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"Forms":[]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wufoo.list_forms", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wufoo.list_forms", Credentials: `{"apiKey":"wufoo-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wufoo.get_form", Credentials: wufooTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wufoo.unknown", Credentials: wufooTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newWufooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"Text":"wufoo-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wufoo.list_forms", Credentials: wufooTestCredentials})
	if err == nil || strings.Contains(err.Error(), "wufoo-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newWufooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"Text":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wufoo.list_forms", Credentials: wufooTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
