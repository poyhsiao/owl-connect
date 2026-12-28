package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const xingpanTestCredentials = `{"apiKey":"xingpan-secret"}`

func newXingpanTestExecutor(t *testing.T, handler http.HandlerFunc) *xingpanExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewXingpanExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestXingpanActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotForm string
	executor := newXingpanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotPath, gotForm = r.URL.Path, r.Form.Encode()
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/Horoscope/index":
			_, _ = w.Write([]byte(`[{"text":"daily"}]`))
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	})

	birth := map[string]any{"birthday": "1990-01-01 12:00:00", "longitude": float64(121), "latitude": float64(25), "timezone": float64(8)}
	checks := []struct {
		action, path string
		input        map[string]any
		key          string
	}{
		{"xingpan.get_chart_config", "/common/planetconfig", map[string]any{}, "config"},
		{"xingpan.get_daily_horoscope", "/Horoscope/index", map[string]any{"date": "2026-01-02", "sign": "aries"}, "horoscopes"},
		{"xingpan.calculate_natal_chart", "/chart/natal", map[string]any{"birth": birth}, "chart"},
		{"xingpan.calculate_comparison_chart", "/chart/comparision", map[string]any{"people": []any{map[string]any{"birth": birth}, map[string]any{"birth": birth}}}, "chart"},
		{"xingpan.calculate_solar_return_chart", "/chart/solarreturn", map[string]any{"birth": birth, "returnReference": map[string]any{"dateTime": "2026-01-01 12:00:00", "longitude": float64(121), "latitude": float64(25), "timezone": float64(8)}}, "chart"},
	}
	for _, check := range checks {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: check.action, Credentials: xingpanTestCredentials, Input: check.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", check.action, err)
		}
		if gotPath != check.path || !strings.Contains(gotForm, "access_token=xingpan-secret") {
			t.Fatalf("%s: path=%s form=%s", check.action, gotPath, gotForm)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: out=%#v", check.action, out)
		}
		switch check.key {
		case "chart", "config":
			if record[check.key] == nil {
				t.Fatalf("%s: %s missing in %#v", check.action, check.key, record)
			}
		default:
			if value, ok := record[check.key].([]any); !ok || len(value) == 0 {
				t.Fatalf("%s: %s=%#v", check.action, check.key, record[check.key])
			}
		}
	}
}

func TestXingpanValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newXingpanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xingpan.get_chart_config", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xingpan.calculate_natal_chart", Credentials: xingpanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xingpan.unknown", Credentials: xingpanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newXingpanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"msg":"xingpan-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xingpan.get_chart_config", Credentials: xingpanTestCredentials})
	if err == nil || strings.Contains(err.Error(), "xingpan-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newXingpanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"msg":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "xingpan.get_chart_config", Credentials: xingpanTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
