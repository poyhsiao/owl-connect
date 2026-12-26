package knowledge

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const qichachaTestCredential = `{"appKey":"qichacha-app","secretKey":"qichacha-secret"}`

func newQichachaTestExecutor(t *testing.T, handler http.HandlerFunc) *qichachaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &qichachaExecutor{client: server.Client(), baseURL: server.URL}
}

func TestQichachaShareholders(t *testing.T) {
	t.Parallel()

	executor := newQichachaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ECIPartner/GetList" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("key") != "qichacha-app" || r.URL.Query().Get("searchKey") != "Acme" || r.URL.Query().Get("pageIndex") != "2" {
			t.Errorf("query = %v", r.URL.Query())
		}
		timespan := r.Header.Get("Timespan")
		want := md5.Sum([]byte("qichacha-app" + timespan + "qichacha-secret"))
		if r.Header.Get("Token") != strings.ToUpper(hex.EncodeToString(want[:])) {
			t.Errorf("token mismatch")
		}
		_, _ = w.Write([]byte(`{"Status":"200","Paging":{"PageIndex":2,"PageSize":5,"TotalRecords":1},"Result":{"VerifyResult":1,"Data":[{"KeyNo":"k1","StockName":"Alice","StockPercent":"50%","SubscribedList":[{"Capital":"100","Date":"2020-01-01"}]}]}}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "qichacha.list_company_shareholders",
		Credentials: qichachaTestCredential,
		Input:       map[string]any{"searchKey": "Acme", "pageIndex": 2, "pageSize": 5},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	result := out.(map[string]any)
	shareholders, ok := result["shareholders"].([]any)
	if !ok || len(shareholders) != 1 {
		t.Fatalf("shareholders = %#v", result["shareholders"])
	}
	first := shareholders[0].(map[string]any)
	if first["name"] != "Alice" || first["keyNo"] != "k1" || len(first["subscriptions"].([]any)) != 1 {
		t.Fatalf("shareholder = %#v", first)
	}
	if result["totalRecords"] != 1 || result["pageIndex"] != 2 {
		t.Fatalf("paging = %#v", result)
	}
}

func TestQichachaErrors(t *testing.T) {
	t.Parallel()

	executor := newQichachaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/HistoryInvestmentCheck/GetList" {
			_, _ = w.Write([]byte(`{"Status":"200","Result":[{"CompanyName":"Beta Ltd","RegistCapi":"100万"}]}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"Status":"401","Message":"Invalid SecretKey qichacha-secret"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "qichacha.list_company_historical_investments",
		Credentials: qichachaTestCredential,
		Input:       map[string]any{"searchKey": "Beta"},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	entries := out.(map[string]any)["historicalInvestments"].([]any)
	if entries[0].(map[string]any)["companyName"] != "Beta Ltd" {
		t.Fatalf("entry = %#v", entries[0])
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "qichacha.list_company_shareholders",
		Credentials: qichachaTestCredential,
		Input:       map[string]any{"searchKey": "Acme"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "qichacha-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "qichacha.list_company_shareholders",
		Credentials: `{"appKey":"x"}`,
		Input:       map[string]any{"searchKey": "Acme"},
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "qichacha.list_company_shareholders",
		Credentials: qichachaTestCredential,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", 422)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qichacha.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
