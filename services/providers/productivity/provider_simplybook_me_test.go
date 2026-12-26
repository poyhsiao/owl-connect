package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const simplybookMeTestCredentials = `{"apiKey":"sb-secret","companyLogin":"demo-co"}`

func newSimplybookMeTestExecutor(t *testing.T, handler http.HandlerFunc) *simplybookMeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSimplybookMeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSimplybookMeActions(t *testing.T) {
	t.Parallel()
	var gotMethods []string
	var gotCompanyLogin, gotToken string
	executor := newSimplybookMeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		gotMethods = append(gotMethods, request.Method)
		if gotCompanyLogin = r.Header.Get("X-Company-Login"); gotCompanyLogin != "" {
			gotToken = r.Header.Get("X-Token")
		}
		var result any
		switch request.Method {
		case "getToken":
			result = "rpc-token"
		case "getCompanyInfo":
			result = map[string]any{"name": "Demo Co"}
		case "getEventList", "getUnitList":
			result = map[string]any{"1": map[string]any{"id": 1}}
		case "getAvailableUnits":
			result = []any{float64(7), float64(8)}
		case "getStartTimeMatrix":
			result = map[string]any{"2026-12-26": []any{"09:00", "10:00"}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "result": result, "id": 1})
	})

	for _, tc := range []struct {
		action, method string
		input          map[string]any
	}{
		{"simplybook_me.get_company_info", "getCompanyInfo", nil},
		{"simplybook_me.list_services", "getEventList", map[string]any{"isVisibleOnly": true}},
		{"simplybook_me.list_performers", "getUnitList", nil},
		{"simplybook_me.get_available_units", "getAvailableUnits", map[string]any{"serviceId": "1", "dateTime": "2026-12-26"}},
		{"simplybook_me.get_start_time_matrix", "getStartTimeMatrix", map[string]any{"from": "2026-12-26", "to": "2026-12-27", "serviceId": "1", "performerId": "7"}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: simplybookMeTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethods[0] != "getToken" || gotMethods[1] != tc.method || gotCompanyLogin != "demo-co" || gotToken != "rpc-token" {
			t.Fatalf("%s methods=%v login=%s token=%s", tc.action, gotMethods, gotCompanyLogin, gotToken)
		}
		if out == nil {
			t.Fatalf("%s out=nil", tc.action)
		}
		if tc.action == "simplybook_me.get_start_time_matrix" && out.(map[string]any)["timesByDate"].(map[string]any)["2026-12-26"].([]string)[0] != "09:00" {
			t.Fatalf("out=%#v", out)
		}
		gotMethods = nil
	}
}

func TestSimplybookMeValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSimplybookMeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request.Method == "getToken" {
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","result":"rpc-token","id":1}`))
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","error":{"code":-32602,"message":"bad input"},"id":1}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simplybook_me.get_available_units", Input: map[string]any{"serviceId": "1"}, Credentials: simplybookMeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	bad := newSimplybookMeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","error":{"code":-33001,"message":"bad sb-secret"},"id":1}`))
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simplybook_me.get_company_info", Credentials: simplybookMeTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "sb-secret") {
		t.Fatalf("expected redacted auth error, got %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":"k"}`, `{"apiKey":"k","companyLogin":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "simplybook_me.get_company_info", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simplybook_me.unknown", Credentials: simplybookMeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
