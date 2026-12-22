package finance

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestAllRatesTodayExecutorLatestAndConvert(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/USD":
			_, _ = io.WriteString(
				w,
				`{"result":"success","base_code":"USD","date":"2026-12-20","rates":{"EUR":0.9,"JPY":150},"attribution":"ECB"}`,
			)
		case "/latest/XXX":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(
				w,
				`{"result":"error","error-type":"unsupported-code","message":"unsupported code XXX"}`,
			)
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	})

	executor := NewAllRatesTodayExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "allratestoday.get_latest_rates",
		Input:    map[string]any{"symbols": []any{"EUR"}},
	})
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	rates := out.(map[string]any)["rates"].(map[string]any)
	if len(rates) != 1 || rates["EUR"] != 0.9 {
		t.Fatalf("rates = %#v", rates)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "allratestoday.convert",
		Input:    map[string]any{"from": "usd", "to": "JPY", "amount": float64(2)},
	})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if converted := out.(map[string]any); converted["rate"] != 150.0 || converted["result"] != 300.0 {
		t.Fatalf("converted = %#v", converted)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "allratestoday.get_latest_rates",
		Input:    map[string]any{"symbols": []any{"GBP"}},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "allratestoday.get_latest_rates",
		Input:    map[string]any{"base": "XXX"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
