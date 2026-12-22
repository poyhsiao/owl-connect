package knowledge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dealroomTestCredentials = `{"apiKey":"secret"}`

func newDealroomTestExecutor(t *testing.T, handler http.HandlerFunc) *DealroomExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DealroomExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDealroomSearch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action string
		family string
	}{
		{"dealroom.search_companies", "companies"},
		{"dealroom.search_investors", "investors"},
		{"dealroom.search_transactions", "transactions"},
	}
	for _, test := range tests {
		t.Run(test.family, func(t *testing.T) {
			t.Parallel()

			var request map[string]any
			executor := newDealroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/"+test.family {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &request)
				_, _ = io.WriteString(w, `{"total":2,"items":[{"name":"Acme"},{"name":"Globex"}]}`)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: dealroomTestCredentials,
				Input: map[string]any{
					"keyword":          "fintech",
					"keywordType":      "default_next",
					"keywordMatchType": "any",
					"formData":         map[string]any{"must": map[string]any{"industries": []any{"fintech"}}, "mustNot": map[string]any{"name": "Closed"}},
					"fields":           "name,website",
					"sort":             "-name",
					"limit":            25,
					"offset":           5,
				},
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}

			for key, want := range map[string]any{
				"keyword":            "fintech",
				"keyword_type":       "default_next",
				"keyword_match_type": "any",
				"fields":             "name,website",
				"sort":               "-name",
				"limit":              float64(25),
				"offset":             float64(5),
			} {
				if request[key] != want {
					t.Errorf("body[%s] = %#v, want %#v", key, request[key], want)
				}
			}
			form, _ := request["form_data"].(map[string]any)
			if _, ok := form["must"]; !ok {
				t.Errorf("form_data = %#v, want must", form)
			}
			if _, ok := form["must_not"]; !ok {
				t.Errorf("form_data = %#v, want must_not", form)
			}
			if _, ok := form["should"]; ok {
				t.Errorf("form_data = %#v, want no should", form)
			}

			record := out.(map[string]any)
			if record["total"] != float64(2) {
				t.Fatalf("output = %#v", record)
			}
		})
	}
}

func TestDealroomInputValidation(t *testing.T) {
	t.Parallel()

	executor := newDealroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Dealroom")
	})

	tests := []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"keyword array without default_next", "dealroom.search_companies", map[string]any{"keyword": []any{"a"}}},
		{"match type without default_next", "dealroom.search_companies", map[string]any{"keywordMatchType": "all"}},
		{"transactions page too large", "dealroom.search_transactions", map[string]any{"limit": 90, "offset": 11}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: dealroomTestCredentials,
				Input:       test.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestDealroomUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"bad request", http.StatusBadRequest, "provider_error", http.StatusBadRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDealroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"upstream failure"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "dealroom.search_companies",
				Credentials: dealroomTestCredentials,
				Input:       map[string]any{},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestDealroomMalformedResponse(t *testing.T) {
	t.Parallel()

	executor := newDealroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `"not an object"`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "dealroom.search_companies",
		Credentials: dealroomTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestDealroomCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newDealroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling Dealroom")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "dealroom.search_companies",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDealroomUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newDealroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach Dealroom")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "dealroom.get_company",
		Credentials: dealroomTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
