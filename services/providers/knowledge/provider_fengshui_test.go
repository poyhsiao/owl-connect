package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fengshuiTestExecutor(t *testing.T, handler http.HandlerFunc) *fengshuiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFengshuiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fengshuiExecute(executor *fengshuiExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFengshuiExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  map[string]string
	}{
		{"fengshui.get_zodiac_year", map[string]any{"year": 2024}, "/zodiac/year", map[string]string{"year": "2024", "calendar": "lunar"}},
		{"fengshui.get_zodiac_month", map[string]any{"date": "2024-01-15"}, "/zodiac/month", map[string]string{"date": "2024-01-15", "calendar": "lunar"}},
		{"fengshui.get_zodiac_day", map[string]any{"date": "2024-01-15"}, "/zodiac/day", map[string]string{"date": "2024-01-15"}},
		{"fengshui.get_zodiac_hour", map[string]any{"time": "14:30"}, "/zodiac/hour", map[string]string{"time": "14:30"}},
		{"fengshui.get_zodiac_allies", map[string]any{"animal": "rat"}, "/zodiac/allies", map[string]string{"animal": "Rat", "calendar": "lunar"}},
		{"fengshui.get_zodiac_enemy", map[string]any{"animal": "Ox"}, "/zodiac/enemy", map[string]string{"animal": "Ox", "calendar": "lunar"}},
		{"fengshui.get_zodiac_secret_friend", map[string]any{"animal": "tiger"}, "/zodiac/secret-friend", map[string]string{"animal": "Tiger", "calendar": "lunar"}},
		{"fengshui.get_zodiac_peach_blossom", map[string]any{"animal": "rabbit"}, "/zodiac/peach-blossom", map[string]string{"animal": "Rabbit", "calendar": "lunar"}},
		{"fengshui.get_compatibility", map[string]any{"animal1": "rat", "animal2": "ox", "type": "love"}, "/compatibility/love", map[string]string{"animal1": "Rat", "animal2": "Ox", "calendar": "lunar"}},
		{"fengshui.get_kua", map[string]any{"year": 1990, "gender": "male"}, "/feng-shui/kua", map[string]string{"year": "1990", "gender": "male", "calendar": "lunar"}},
		{"fengshui.get_eight_mansions", map[string]any{"kua": 3}, "/feng-shui/eight-mansions", map[string]string{"kua": "3"}},
		{"fengshui.get_flying_star", map[string]any{"year": 2024}, "/feng-shui/flying-star", map[string]string{"year": "2024"}},
		{"fengshui.check_lucky_dimension", map[string]any{"width": 100}, "/feng-shui/lucky-dimension", map[string]string{"width": "100", "unit": "mm"}},
		{"fengshui.get_key_status", nil, "/me", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, apiKey string
			var query url.Values
			executor := fengshuiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, apiKey, query = r.Method, r.URL.Path, r.Header.Get("X-API-Key"), r.URL.Query()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})

			out, err := fengshuiExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != http.MethodGet || path != tc.path || apiKey != "secret" {
				t.Fatalf("request = %s %s apiKey=%q", method, path, apiKey)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			if query.Has("type") {
				t.Fatalf("type must not be sent as a query parameter: %s", query.Encode())
			}
			record, ok := out.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFengshuiExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := fengshuiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"fengshui.unknown", nil, contract.ErrActionNotFound.Code},
		{"fengshui.get_zodiac_day", map[string]any{"date": "1600-01-01"}, contract.ErrInvalidInput.Code},
		{"fengshui.get_zodiac_day", map[string]any{"date": "2400-01-01"}, contract.ErrInvalidInput.Code},
		{"fengshui.get_compatibility", map[string]any{"animal1": "rat", "animal2": "ox"}, contract.ErrInvalidInput.Code},
		{"fengshui.get_compatibility", map[string]any{"animal1": "rat", "animal2": "ox", "type": "other"}, contract.ErrInvalidInput.Code},
		{"fengshui.check_lucky_dimension", map[string]any{"unit": "km"}, contract.ErrInvalidInput.Code},
		{"fengshui.get_zodiac_year", map[string]any{"calendar": "gregorian"}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := fengshuiExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFengshuiExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := fengshuiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := fengshuiExecute(executor, "fengshui.get_key_status", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := fengshuiExecute(executor, "fengshui.get_key_status", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	invalid := fengshuiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"errors":[{"parameter":"date","message":"bad secret"}]}`))
	})
	_, err = fengshuiExecute(invalid, "fengshui.get_key_status", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := fengshuiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = fengshuiExecute(rateLimited, "fengshui.get_key_status", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
