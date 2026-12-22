package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const leadiqTestCredentials = `{"apiKey":"secret"}`

func newLeadiqTestExecutor(t *testing.T, handler http.HandlerFunc) *LeadiqExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &LeadiqExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestLeadiqActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		action    string
		input     map[string]any
		payload   string
		outputKey string
		check     func(t *testing.T, request map[string]any)
	}{
		{
			name:      "get account",
			action:    "leadiq.get_account",
			payload:   `{"data":{"account":{"plans":[{"name":"Growth"}]}}}`,
			outputKey: "plans",
		},
		{
			name:      "search people",
			action:    "leadiq.search_people",
			input:     map[string]any{"email": "person@example.com", "firstName": "  Ann  ", "company": map[string]any{"domain": " example.com "}},
			payload:   `{"data":{"searchPeople":{"totalResults":1,"hasMore":false,"results":[]}}}`,
			outputKey: "totalResults",
			check: func(t *testing.T, request map[string]any) {
				variables := request["variables"].(map[string]any)
				input := variables["input"].(map[string]any)
				if input["firstName"] != "Ann" {
					t.Errorf("firstName = %#v", input["firstName"])
				}
				company := input["company"].(map[string]any)
				if company["domain"] != "example.com" {
					t.Errorf("company = %#v", company)
				}
			},
		},
		{
			name:      "search company",
			action:    "leadiq.search_company",
			input:     map[string]any{"domain": " example.com "},
			payload:   `{"data":{"searchCompany":{"totalResults":1,"results":[]}}}`,
			outputKey: "totalResults",
			check: func(t *testing.T, request map[string]any) {
				input := request["variables"].(map[string]any)["input"].(map[string]any)
				if input["domain"] != "example.com" {
					t.Errorf("domain = %#v", input["domain"])
				}
			},
		},
		{
			name:      "flat advanced search",
			action:    "leadiq.flat_advanced_search",
			input:     map[string]any{"roles": []any{" Eng "}, "limit": 10},
			payload:   `{"data":{"flatAdvancedSearch":{"totalPeople":1,"people":[{"id":"p1"}]}}}`,
			outputKey: "totalPeople",
			check: func(t *testing.T, request map[string]any) {
				input := request["variables"].(map[string]any)["input"].(map[string]any)
				contactFilter := input["contactFilter"].(map[string]any)
				roles := contactFilter["roles"].([]any)
				if roles[0] != "Eng" {
					t.Errorf("roles = %#v", roles)
				}
				if input["limit"] != float64(10) {
					t.Errorf("limit = %#v", input["limit"])
				}
			},
		},
		{
			name:      "grouped advanced search",
			action:    "leadiq.grouped_advanced_search",
			input:     map[string]any{"seniorities": []any{"vp"}},
			payload:   `{"data":{"groupedAdvancedSearch":{"totalCompanies":1,"companies":[]}}}`,
			outputKey: "totalCompanies",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var request map[string]any
			executor := newLeadiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Basic secret" {
					t.Errorf("Authorization = %q", got)
				}
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &request)
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: leadiqTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.outputKey]; !ok {
				t.Errorf("output = %#v, want %s", out, test.outputKey)
			}
			if test.check != nil {
				test.check(t, request)
			}
		})
	}
}

func TestLeadiqInputValidation(t *testing.T) {
	t.Parallel()

	executor := newLeadiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling LeadIQ")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"leadiq.search_people", map[string]any{}},
		{"leadiq.search_company", map[string]any{}},
		{"leadiq.flat_advanced_search", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: leadiqTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestLeadiqGraphQLErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		payload string
		code    string
		want    int
	}{
		{"validation", `{"errors":[{"message":"bad input","extensions":{"response":{"status":422}}}]}`, "invalid_input", http.StatusUnprocessableEntity},
		{"server", `{"errors":[{"message":"boom"}]}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newLeadiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "leadiq.get_account",
				Credentials: leadiqTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestLeadiqUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"payment required", http.StatusPaymentRequired, "provider_error", http.StatusPaymentRequired},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newLeadiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"errors":[{"message":"upstream failure"}]}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "leadiq.get_account",
				Credentials: leadiqTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestLeadiqMalformedResponse(t *testing.T) {
	t.Parallel()

	executor := newLeadiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "leadiq.get_account",
		Credentials: leadiqTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestLeadiqCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newLeadiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling LeadIQ")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "leadiq.get_account",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestLeadiqUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newLeadiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach LeadIQ")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "leadiq.enrich_person",
		Credentials: leadiqTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
