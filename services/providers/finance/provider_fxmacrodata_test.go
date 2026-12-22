package finance

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestFXMacroDataExecutorRequestShapesAndErrors(t *testing.T) {
	t.Parallel()
	type recordedRequest struct {
		path  string
		query url.Values
		key   string
	}
	var requests []recordedRequest
	status := http.StatusOK
	body := `{"currency":"USD","indicator":"inflation","data":[{"date":"2026-08-31","val":3.4}],"pagination":{"has_more":true,"next_offset":1}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(
			requests,
			recordedRequest{path: r.URL.Path, query: r.URL.Query(), key: r.Header.Get("x-api-key")},
		)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewFXMacroDataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	cases := []struct {
		action      string
		input       map[string]any
		credentials string
		path        string
		key         string
	}{
		{
			"fxmacrodata.get_announcements",
			map[string]any{
				"currency":  "USD",
				"indicator": "Inflation",
				"startDate": "2026-01-01",
				"limit":     12,
			},
			"",
			"/v1/announcements/usd/inflation",
			"",
		},
		{
			"fxmacrodata.get_latest_announcements",
			map[string]any{"currency": "eur"},
			"",
			"/v1/announcements/eur/latest",
			"",
		},
		{
			"fxmacrodata.get_release_calendar",
			map[string]any{"currency": "usd", "indicator": "non_farm_payrolls"},
			"",
			"/v1/calendar/usd",
			"",
		},
		{
			"fxmacrodata.get_data_catalogue",
			map[string]any{"currency": "usd"},
			"",
			"/v1/data_catalogue/usd",
			"",
		},
		{
			"fxmacrodata.get_forex",
			map[string]any{"base": "eur", "quote": "usd", "offset": 2},
			`{"apiKey":"test-key"}`,
			"/v1/forex/eur/usd",
			"test-key",
		},
		{"fxmacrodata.get_cot", map[string]any{"currency": "usd"}, "", "/v1/cot/usd", ""},
	}
	for i, tc := range cases {
		out, err := executor.Execute(
			ctx,
			contract.ExecuteRequest{ActionID: tc.action, Input: tc.input, Credentials: tc.credentials},
		)
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if pagination, _ := out.(map[string]any)["pagination"].(map[string]any); pagination["has_more"] != true {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
		request := requests[i]
		if request.path != tc.path || request.key != tc.key {
			t.Fatalf("%s request = %#v", tc.action, request)
		}
	}
	if got := requests[0].query; got.Get("start_date") != "2026-01-01" ||
		got.Get("limit") != "12" ||
		got.Has("offset") {
		t.Fatalf("announcements query = %v", got)
	}
	if got := requests[2].query; got.Get("indicator") != "non_farm_payrolls" {
		t.Fatalf("calendar query = %v", got)
	}
	if got := requests[4].query; got.Get("offset") != "2" {
		t.Fatalf("forex query = %v", got)
	}

	// Invalid input never reaches the upstream.
	before := len(requests)
	for _, input := range []map[string]any{
		{"currency": "usdx", "indicator": "inflation"},
		{"currency": "usd", "indicator": "../latest"},
		{"currency": "usd", "indicator": "inflation", "limit": 101},
		{"currency": "usd", "indicator": "inflation", "startDate": "2026-1-1"},
	} {
		_, err := executor.Execute(
			ctx,
			contract.ExecuteRequest{ActionID: "fxmacrodata.get_announcements", Input: input},
		)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	// A key that cannot be an HTTP header value is refused without echoing it.
	_, err := executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID:    "fxmacrodata.get_forex",
			Input:       map[string]any{"base": "eur", "quote": "usd"},
			Credentials: `{"apiKey":"abc\nsecret-value"}`,
		},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if len(requests) != before {
		t.Fatalf("invalid input reached upstream: %d requests", len(requests)-before)
	}

	// A keyless request for paid data is reported as invalid input.
	status, body = http.StatusUnauthorized, `{"detail":"This endpoint requires an Individual or Business API key.","code":"api_key_required"}`
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "fxmacrodata.get_cot", Input: map[string]any{"currency": "eur"}},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	// A rejected key is an upstream authorization failure.
	status, body = http.StatusUnauthorized, `{"detail":"API key not recognised.","code":"invalid_api_key"}`
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID:    "fxmacrodata.get_latest_announcements",
			Input:       map[string]any{"currency": "eur"},
			Credentials: `{"apiKey":"revoked"}`,
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	// Upstream rate limiting keeps its own code.
	status, body = http.StatusTooManyRequests, `{"detail":"slow down"}`
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "fxmacrodata.get_data_catalogue",
			Input:    map[string]any{"currency": "usd"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	// An unknown indicator stays a not-found provider error.
	status, body = http.StatusNotFound, `{"detail":"Unsupported currency (USD) or indicator (cpi_core)."}`
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "fxmacrodata.get_announcements",
			Input:    map[string]any{"currency": "usd", "indicator": "cpi_core"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	// The key is removed from upstream error text.
	status, body = http.StatusForbidden, `{"detail":"Key test-key is not active."}`
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID:    "fxmacrodata.get_cot",
			Input:       map[string]any{"currency": "eur"},
			Credentials: `{"apiKey":"test-key"}`,
		},
	)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "test-key") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error = %v", err)
	}

	// Unknown actions are indistinguishable from nonexistent ones.
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "fxmacrodata.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
