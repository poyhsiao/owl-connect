package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const neverbounceTestCredentials = `{"apiKey":"neverbounce-secret"}`

func newNeverbounceTestExecutor(t *testing.T, handler http.HandlerFunc) *neverbounceExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNeverbounceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNeverbounceActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		form   string
		ctype  string
		output string
	}{
		{"neverbounce.get_account_info", nil, http.MethodGet, "/account/info", "key=neverbounce-secret", "", "", `{"status":"success","credits_info":{}}`},
		{"neverbounce.single_check", map[string]any{"email": "a@b.com", "address_info": true}, http.MethodGet, "/single/check", "address_info=1&email=a%40b.com&key=neverbounce-secret", "", "", `{"status":"success","result":"valid"}`},
		{"neverbounce.create_job", map[string]any{"input_location": "remote_url", "input": "https://example.com/list.csv", "auto_parse": true}, http.MethodPost, "/jobs/create", "", "auto_parse=true&input=https%3A%2F%2Fexample.com%2Flist.csv&input_location=remote_url&key=neverbounce-secret", "application/x-www-form-urlencoded;charset=UTF-8", `{"status":"success","job_id":42}`},
		{"neverbounce.parse_job", map[string]any{"job_id": 42, "auto_start": false}, http.MethodPost, "/jobs/parse", "", "auto_start=false&job_id=42&key=neverbounce-secret", "application/x-www-form-urlencoded;charset=UTF-8", `{"status":"success"}`},
		{"neverbounce.start_job", map[string]any{"job_id": 42, "run_sample": true}, http.MethodPost, "/jobs/start", "", "job_id=42&key=neverbounce-secret&run_sample=true", "application/x-www-form-urlencoded;charset=UTF-8", `{"status":"success"}`},
		{"neverbounce.get_job_status", map[string]any{"job_id": 42}, http.MethodGet, "/jobs/status", "job_id=42&key=neverbounce-secret", "", "", `{"status":"success","job_status":"complete"}`},
		{"neverbounce.get_job_results", map[string]any{"job_id": 42, "page": 2, "items_per_page": 10}, http.MethodGet, "/jobs/results", "items_per_page=10&job_id=42&key=neverbounce-secret&page=2", "", "", `{"status":"success","results":[]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNeverbounceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if tc.form != "" {
					if ctype := r.Header.Get("content-type"); ctype != tc.ctype {
						t.Errorf("content-type = %q, want %q", ctype, tc.ctype)
					}
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Fatalf("read form: %v", err)
					}
					if got := string(body); got != tc.form {
						t.Errorf("form = %q, want %q", got, tc.form)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: neverbounceTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNeverbounceDownloadResults(t *testing.T) {
	t.Parallel()

	executor := newNeverbounceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jobs/download" || r.URL.Query().Get("job_id") != "42" || r.URL.Query().Get("key") != "neverbounce-secret" {
			t.Errorf("unexpected request %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", `attachment; filename="results.csv"`)
		_, _ = w.Write([]byte("email,status\na@b.com,valid\n"))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neverbounce.download_job_results", Input: map[string]any{"job_id": 42}, Credentials: neverbounceTestCredentials,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	result, ok := out.(map[string]any)
	if !ok || result["filename"] != "results.csv" || !strings.Contains(result["csv"].(string), "a@b.com,valid") {
		t.Fatalf("unexpected download result: %#v", out)
	}
}

func TestNeverbounceValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNeverbounceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"neverbounce-secret invalid"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"neverbounce.single_check", map[string]any{}},
		{"neverbounce.create_job", map[string]any{"input_location": "bad", "input": "x"}},
		{"neverbounce.parse_job", map[string]any{}},
		{"neverbounce.get_job_status", map[string]any{"job_id": 0}},
		{"neverbounce.download_job_results", map[string]any{}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: neverbounceTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neverbounce.get_account_info", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neverbounce.get_account_info", Credentials: neverbounceTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "neverbounce-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neverbounce.unknown", Credentials: neverbounceTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNeverbounceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neverbounce.get_account_info", Credentials: neverbounceTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
