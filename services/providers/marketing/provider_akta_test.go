package marketing

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const aktaTestCredentials = `{"apiKey":"secret"}`

func newAktaTestExecutor(t *testing.T, handler http.HandlerFunc) *AktaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &AktaExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestAktaSearchCompanies(t *testing.T) {
	t.Parallel()

	executor := newAktaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/company/search/" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "secret" {
			t.Fatalf("x-api-key = %q", r.Header.Get("x-api-key"))
		}
		if r.URL.Query().Get("query") != "canva" {
			t.Fatalf("query = %#v", r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"data":[{"uuid":"c-1","name":"Canva"}],"credits_consumed":1}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "akta.search_companies",
		Credentials: aktaTestCredentials,
		Input:       map[string]any{"query": "canva"},
	})
	if err != nil {
		t.Fatalf("search_companies: %v", err)
	}
	if len(out.(map[string]any)["data"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
}

func TestAktaSearchNewsNoContent(t *testing.T) {
	t.Parallel()

	executor := newAktaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "akta.search_news",
		Credentials: aktaTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_news: %v", err)
	}
	if len(out.(map[string]any)["data"].([]any)) != 0 {
		t.Fatalf("output = %#v", out)
	}
}

func TestAktaAddCompanyAndAdditionResult(t *testing.T) {
	t.Parallel()

	executor := newAktaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/company/addition-requests/" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":{"request_id":"request-1","status":"pending","domain":"example.com"}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "akta.add_company",
		Credentials: aktaTestCredentials,
		Input:       map[string]any{"company_name": "Example", "website": "https://example.com"},
	})
	if err != nil {
		t.Fatalf("add_company: %v", err)
	}
	handle := out.(map[string]any)["handle"].(map[string]any)
	if handle["request_id"] != "request-1" {
		t.Fatalf("handle = %#v", handle)
	}

	// An already existing company completes without another upstream call.
	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "akta.get_addition_result",
		Credentials: aktaTestCredentials,
		Input:       map[string]any{"handle": map[string]any{"company": map[string]any{"uuid": "c-1"}}},
	})
	if err != nil {
		t.Fatalf("get_addition_result: %v", err)
	}
	record := result.(map[string]any)
	if record["status"] != "completed" || record["company"].(map[string]any)["uuid"] != "c-1" {
		t.Fatalf("result = %#v", record)
	}
}

func TestAktaRequestStatusNormalization(t *testing.T) {
	t.Parallel()

	executor := newAktaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/status/request-1/" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"request_id":"request-1","data":{"detail":{"status":"completed","company_uuid":"c-1"}}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "akta.get_addition_result",
		Credentials: aktaTestCredentials,
		Input:       map[string]any{"handle": map[string]any{"request_id": "request-1"}},
	})
	if err != nil {
		t.Fatalf("get_addition_result: %v", err)
	}
	record := out.(map[string]any)
	if record["status"] != "completed" || record["detail"].(map[string]any)["company_uuid"] != "c-1" {
		t.Fatalf("result = %#v", record)
	}
}

func TestAktaInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAktaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name  string
		input map[string]any
	}{
		{name: "missing handle"},
		{name: "handle without request id", input: map[string]any{"handle": map[string]any{}}},
		{name: "blank request id", input: map[string]any{"handle": map[string]any{"request_id": " "}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "akta.get_addition_result",
				Credentials: aktaTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAktaCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAktaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "akta.search_companies",
			Credentials: credentials,
			Input:       map[string]any{"query": "canva"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAktaUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusBadRequest, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAktaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"detail":"failed","code":"bad_request"}`))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "akta.search_companies",
				Credentials: aktaTestCredentials,
				Input:       map[string]any{"query": "canva"},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}
