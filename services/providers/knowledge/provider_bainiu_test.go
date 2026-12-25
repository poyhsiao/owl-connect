package knowledge

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bainiuTestCredentials = `{"apiKey":"client-key","clientId":"client-id"}`

func newBainiuTestExecutor(t *testing.T, handler http.HandlerFunc) *bainiuExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBainiuExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func bainiuTestForm(t *testing.T, r *http.Request) map[string]string {
	t.Helper()

	if err := r.ParseMultipartForm(1 << 20); err != nil {
		t.Fatalf("parse multipart form: %v", err)
	}
	form := map[string]string{}
	for name, values := range r.MultipartForm.Value {
		if len(values) > 0 {
			form[name] = values[0]
		}
	}

	return form
}

func TestBainiuActions(t *testing.T) {
	t.Parallel()

	var headers http.Header
	var forms []map[string]string
	executor := newBainiuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		headers = r.Header.Clone()
		forms = append(forms, bainiuTestForm(t, r))
		_, _ = io.WriteString(w, `{"code":"200","message":"ok","result":{"ok":true}}`)
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"bainiu.resolve_companies", map[string]any{"key": "Acme", "key_type": "1"}},
		{"bainiu.search_companies", map[string]any{"data": map[string]any{"dsl_query": map[string]any{"must": []any{}}, "page_index": 2, "page_size": nil, "sort": map[string]any{"field": "asc"}}}},
		{"bainiu.get_company", map[string]any{"key": "Acme"}},
		{"bainiu.list_company_branches", map[string]any{"key": "Acme", "page_index": 1, "page_size": 20}},
		{"bainiu.list_company_shareholders", map[string]any{"key": "Acme"}},
		{"bainiu.list_company_changes", map[string]any{"key": "Acme", "alttype": "01", "altdate_start": "2025-01-01", "altdate_end": "2025-02-01"}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Input:       tc.input,
			Credentials: bainiuTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)["result"] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	if headers.Get("CLIENTID") != "client-id" {
		t.Fatalf("CLIENTID = %q", headers.Get("CLIENTID"))
	}
	timestamp := headers.Get("TIMESPAN")
	if timestamp == "" {
		t.Fatal("TIMESPAN is empty")
	}
	sum := md5.Sum([]byte("client-id-" + timestamp + "-client-key"))
	if headers.Get("Authorization") != strings.ToUpper(hex.EncodeToString(sum[:])) {
		t.Fatalf("Authorization = %q", headers.Get("Authorization"))
	}

	if forms[0]["key"] != "Acme" || forms[0]["key_type"] != "1" {
		t.Fatalf("resolve form = %#v", forms[0])
	}
	if _, ok := forms[0]["version"]; ok {
		t.Fatalf("resolve form = %#v", forms[0])
	}

	var searchData map[string]any
	if err := json.Unmarshal([]byte(forms[1]["data"]), &searchData); err != nil {
		t.Fatalf("search data: %v", err)
	}
	if searchData["page_index"] != "2" || searchData["dsl_query"] == nil || searchData["sort"] == nil {
		t.Fatalf("search data = %#v", searchData)
	}
	if _, ok := searchData["page_size"]; ok {
		t.Fatalf("search data = %#v", searchData)
	}

	if forms[2]["version"] != "A1" {
		t.Fatalf("get form = %#v", forms[2])
	}
	if forms[3]["version"] != "A3" || forms[3]["page_index"] != "1" || forms[3]["page_size"] != "20" {
		t.Fatalf("branches form = %#v", forms[3])
	}
	if forms[4]["version"] != "B1" {
		t.Fatalf("shareholders form = %#v", forms[4])
	}
	if forms[5]["version"] != "A2" || forms[5]["alttype"] != "01" || forms[5]["altdate_start"] != "2025-01-01" {
		t.Fatalf("changes form = %#v", forms[5])
	}
}

func TestBainiuInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBainiuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, request := range []contract.ExecuteRequest{
		{ActionID: "bainiu.resolve_companies", Input: map[string]any{}},
		{ActionID: "bainiu.get_company", Input: map[string]any{"key": " "}},
		{ActionID: "bainiu.search_companies", Input: map[string]any{"data": "nope"}},
	} {
		request.Credentials = bainiuTestCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bainiu.unknown",
		Credentials: bainiuTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestBainiuUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"http error", http.StatusInternalServerError, `{"code":"500","message":"boom"}`, "provider_error", http.StatusBadGateway},
		{"unauthorized", http.StatusUnauthorized, `{"code":"401","message":"invalid client-id"}`, "provider_error", http.StatusBadGateway},
		{"business error", http.StatusOK, `{"code":"500","message":"failed for client-key and client-id"}`, "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, `nope`, "provider_error", http.StatusBadGateway},
		{"not object", http.StatusOK, `[]`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newBainiuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "bainiu.resolve_companies",
				Input:       map[string]any{"key": "Acme"},
				Credentials: bainiuTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if tc.name == "business error" && (strings.Contains(err.Error(), "client-key") || strings.Contains(err.Error(), "client-id")) {
				t.Fatalf("error was not redacted: %v", err)
			}
		})
	}
}

func TestBainiuProxyRedactsClientID(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"echo":"client-id client-key"}`)
	})
	proxy := NewBainiuProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method:      http.MethodGet,
		Path:        "/openapi/v1/company",
		Credentials: bainiuTestCredentials,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "client-id") || strings.Contains(string(response.Body), "client-key") {
		t.Fatalf("credentials leaked in proxy body: %s", response.Body)
	}
}

func TestBainiuCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBainiuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"clientId":"x"}`, `{"apiKey":"x"}`, `{"apiKey":" ","clientId":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "bainiu.resolve_companies",
			Input:       map[string]any{"key": "Acme"},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
