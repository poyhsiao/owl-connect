package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const nasdaqTestCredentials = `{"apiKey":"nasdaq-secret"}`

func newNasdaqTestExecutor(t *testing.T, handler http.HandlerFunc) *nasdaqExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNasdaqExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestNasdaqActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotQuery, gotToken string
	executor := newNasdaqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotToken = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Api-Token")
		switch {
		case strings.HasSuffix(gotPath, "/metadata.json"):
			_, _ = io.WriteString(w, `{"datatable":{"vendor_code":"SHARADAR","datatable_code":"TICKERS","name":"Tickers","description":"desc","columns":[{"name":"ticker","type":"String"}],"filters":[],"primary_key":["ticker"],"premium":false,"status":{"status":"updated"},"data_version":null}}`)
		case strings.Contains(gotQuery, "qopts.export=true"):
			_, _ = io.WriteString(w, `{"datatable_bulk_download":{"file":{"link":"https://example.com/f.csv","status":"fresh","data_snapshot_time":"2026-01-01"},"datatable":{"last_refreshed_time":"2026-01-01"}}}`)
		default:
			_, _ = io.WriteString(w, `{"datatable":{"columns":[{"name":"ticker","type":"String"},{"name":"close","type":"Number"}],"data":[["AAPL",123.5]]},"meta":{"next_cursor_id":null}}`)
		}
	})

	cases := []struct {
		action, path string
		input        map[string]any
	}{
		{"nasdaq.get_datatable_metadata", "/datatables/SHARADAR/TICKERS/metadata.json", map[string]any{"datatableCode": "SHARADAR/TICKERS"}},
		{"nasdaq.get_datatable", "/datatables/SHARADAR/TICKERS.json", map[string]any{"datatableCode": "SHARADAR/TICKERS"}},
		{"nasdaq.get_table_row", "/datatables/SHARADAR/SF1.json", map[string]any{"datatableCode": "SHARADAR/SF1", "filterColumnName": "ticker", "filterColumnValue": "AAPL"}},
		{"nasdaq.get_dividend_history", "/datatables/SHARADAR/SF1.json", map[string]any{"ticker": "AAPL", "date": "2025-01-01"}},
		{"nasdaq.get_analyst_ratings", "/datatables/ZACKS/TP.json", map[string]any{"symbol": "AAPL"}},
		{"nasdaq.get_end_of_day_quote", "/datatables/QUOTEMEDIA/PRICES.json", map[string]any{"ticker": "AAPL"}},
		{"nasdaq.get_real_time_quote", "/datatables/QUOTEMEDIA/PRICES.json", map[string]any{"ticker": "AAPL"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: nasdaqTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != http.MethodGet || gotPath != tc.path || gotToken != "nasdaq-secret" ||
				!strings.Contains(gotQuery, "api_key=nasdaq-secret") || out == nil {
				t.Errorf("got %s %s?%s token=%q out=%#v", gotMethod, gotPath, gotQuery, gotToken, out)
			}
		})
	}
}

func TestNasdaqErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newNasdaqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"quandl_error":{"message":"Invalid api_key nasdaq-secret"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasdaq.get_datatable_metadata", Credentials: nasdaqTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasdaq.get_table_row", Input: map[string]any{"filterColumnName": "ticker"}, Credentials: nasdaqTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasdaq.get_datatable_metadata", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasdaq.unknown", Credentials: nasdaqTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasdaq.get_datatable_metadata", Input: map[string]any{"datatableCode": "SHARADAR/TICKERS"},
		Credentials: nasdaqTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "nasdaq-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
