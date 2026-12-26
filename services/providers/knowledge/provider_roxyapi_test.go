package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const roxyapiTestCredentials = `{"apiKey":"sk_test_secret"}`

func newRoxyapiTestExecutor(t *testing.T, handler http.HandlerFunc) *roxyapiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRoxyapiExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRoxyapiActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		check      func(t *testing.T, body map[string]any)
		response   string
	}{
		{
			action: "roxyapi.get_usage", wantMethod: http.MethodGet, wantPath: "/usage",
			check: func(t *testing.T, body map[string]any) {}, response: `{"credits":42}`,
		},
		{
			action: "roxyapi.search_cities", input: map[string]any{"q": "Taipei", "limit": 3},
			wantMethod: http.MethodGet, wantPath: "/location/search",
			wantQuery: map[string]string{"q": "Taipei", "limit": "3"},
			check:     func(t *testing.T, body map[string]any) {}, response: `{"cities":[]}`,
		},
		{
			action: "roxyapi.get_daily_horoscope", input: map[string]any{"sign": " Aries ", "lang": "en"},
			wantMethod: http.MethodGet, wantPath: "/astrology/horoscope/aries/daily",
			wantQuery: map[string]string{"lang": "en"},
			check:     func(t *testing.T, body map[string]any) {}, response: `{"horoscope":"bright"}`,
		},
		{
			action: "roxyapi.cast_career_tarot", input: map[string]any{"question": "future", "lang": "en"},
			wantMethod: http.MethodPost, wantPath: "/tarot/spreads/career",
			wantQuery: map[string]string{"lang": "en"},
			check: func(t *testing.T, body map[string]any) {
				if body["question"] != "future" {
					t.Fatalf("unexpected body: %#v", body)
				}
			},
			response: `{"cards":[]}`,
		},
		{
			action: "roxyapi.get_almanac_day", input: map[string]any{"date": "2026-01-02"},
			wantMethod: http.MethodGet, wantPath: "/chinese-astrology/calendar/day/2026-01-02",
			check: func(t *testing.T, body map[string]any) {}, response: `{"day":"good"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRoxyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath || r.Header.Get("X-API-Key") != "sk_test_secret" {
					t.Errorf("request = %s %s key=%q", r.Method, r.URL.Path, r.Header.Get("X-API-Key"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				body := map[string]any{}
				if r.Method == http.MethodPost {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				tc.check(t, body)
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: roxyapiTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if len(out.(map[string]any)) == 0 {
				t.Fatalf("empty output")
			}
		})
	}
}

func TestRoxyapiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRoxyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":"rate_limited","error":"sk_test_secret too fast"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "roxyapi.get_usage", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roxyapi.get_usage", Credentials: `{"apiKey":"pk_public"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roxyapi.get_almanac_day", Credentials: roxyapiTestCredentials,
		Input: map[string]any{"date": "1800-01-01"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roxyapi.get_usage", Credentials: roxyapiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sk_test_secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roxyapi.unknown", Credentials: roxyapiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
