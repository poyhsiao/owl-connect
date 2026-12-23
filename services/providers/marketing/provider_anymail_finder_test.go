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

func anymailFinderTestExecutor(t *testing.T, handler http.HandlerFunc) *anymailFinderExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAnymailFinderExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func anymailFinderExecute(t *testing.T, executor *anymailFinderExecutor, action string, input map[string]any, credentials string) (any, error) {
	t.Helper()

	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAnymailFinderGetAccount(t *testing.T) {
	t.Parallel()
	executor := anymailFinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v5.1/account" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("authorization"); got != "secret" {
			t.Errorf("authorization = %q", got)
		}
		_, _ = io.WriteString(w, `{"email":"owner@example.com","credits_left":17}`)
	})

	out, err := anymailFinderExecute(t, executor, "anymail_finder.get_account", nil, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	record := out.(map[string]any)
	if record["email"] != "owner@example.com" || record["creditsLeft"] != float64(17) {
		t.Fatalf("output = %#v", out)
	}
	if raw, ok := record["raw"].(map[string]any); !ok || raw["credits_left"] != float64(17) {
		t.Fatalf("raw = %#v", record["raw"])
	}
}

func TestAnymailFinderPersonAndCompanySearches(t *testing.T) {
	t.Parallel()
	var bodies []map[string]any
	executor := anymailFinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		switch r.URL.Path {
		case "/v5.1/find-email/person":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			_, _ = io.WriteString(w, `{"email":"person@example.com"}`)
		case "/v5.1/find-email/company":
			_, _ = io.WriteString(w, `{"emails":["a@example.com"]}`)
		case "/v5.1/find-email/decision-maker":
			_, _ = io.WriteString(w, `{"email":"boss@example.com"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := anymailFinderExecute(t, executor, "anymail_finder.find_person_email", map[string]any{
		"firstName": "Ada", "lastName": "Lovelace", "companyName": "Example", "linkedinUrl": "https://linkedin.com/in/ada",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("find_person_email: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["email"] != "person@example.com" {
		t.Fatalf("result = %#v", result)
	}
	if bodies[0]["company_name"] != "Example" || bodies[0]["linkedin_url"] != "https://linkedin.com/in/ada" || bodies[0]["domain"] != nil {
		t.Fatalf("person body = %#v", bodies[0])
	}

	if _, err := anymailFinderExecute(t, executor, "anymail_finder.find_company_emails", map[string]any{
		"domain": "example.com", "emailType": "generic",
	}, `{"apiKey":"secret"}`); err != nil {
		t.Fatalf("find_company_emails: %v", err)
	}
	if bodies[1]["domain"] != "example.com" || bodies[1]["email_type"] != "generic" {
		t.Fatalf("company body = %#v", bodies[1])
	}

	if _, err := anymailFinderExecute(t, executor, "anymail_finder.find_decision_maker_email", map[string]any{
		"companyName": "Example", "categories": []any{"engineering", "marketing"},
	}, `{"apiKey":"secret"}`); err != nil {
		t.Fatalf("find_decision_maker_email: %v", err)
	}
	categories, ok := bodies[2]["decision_maker_category"].([]any)
	if !ok || len(categories) != 2 {
		t.Fatalf("decision maker body = %#v", bodies[2])
	}
}

func TestAnymailFinderVerifyEmail(t *testing.T) {
	t.Parallel()
	executor := anymailFinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v5.1/verify-email" {
			t.Errorf("path = %s", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["email"] != "user@example.com" {
			t.Errorf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"email_status":"valid"}`)
	})

	out, err := anymailFinderExecute(t, executor, "anymail_finder.verify_email", map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["email_status"] != "valid" {
		t.Fatalf("result = %#v", result)
	}
}

func TestAnymailFinderInputErrors(t *testing.T) {
	t.Parallel()
	executor := anymailFinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"anymail_finder.find_person_email", map[string]any{"firstName": "Ada"}},
		{"anymail_finder.find_person_email", map[string]any{"fullName": "Ada Lovelace"}},
		{"anymail_finder.find_company_emails", map[string]any{}},
		{"anymail_finder.find_decision_maker_email", map[string]any{}},
		{"anymail_finder.verify_email", map[string]any{}},
		{"anymail_finder.verify_email", map[string]any{"email": 42}},
	} {
		_, err := anymailFinderExecute(t, executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "anymail_finder.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAnymailFinderUpstreamErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"error":"bad email"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := anymailFinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := anymailFinderExecute(t, executor, "anymail_finder.verify_email", map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}

	t.Run("malformed success payload", func(t *testing.T) {
		t.Parallel()
		executor := anymailFinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `not json`)
		})

		_, err := anymailFinderExecute(t, executor, "anymail_finder.verify_email", map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	})

	t.Run("missing account fields", func(t *testing.T) {
		t.Parallel()
		executor := anymailFinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{}`)
		})

		_, err := anymailFinderExecute(t, executor, "anymail_finder.get_account", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	})
}

func TestAnymailFinderCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := anymailFinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := anymailFinderExecute(t, executor, "anymail_finder.get_account", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
