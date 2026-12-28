package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tianyanchaTestCredentials = `{"apiKey":"tianyancha-secret"}`

func newTianyanchaTestExecutor(t *testing.T, handler http.HandlerFunc) *tianyanchaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTianyanchaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTianyanchaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "tianyancha.search_companies", input: map[string]any{"keyword": "Acme", "pageNum": float64(2)}, wantPath: "/services/open/search/2.0", wantQuery: map[string]string{"word": "Acme", "pageNum": "2"}},
		{action: "tianyancha.get_company_basic_info", input: map[string]any{"keyword": "Acme"}, wantPath: "/services/open/ic/baseinfo/normal", wantQuery: map[string]string{"keyword": "Acme"}},
		{action: "tianyancha.list_company_shareholders", input: map[string]any{"keyword": "Acme", "source": float64(1)}, wantPath: "/services/open/ic/holder/2.0", wantQuery: map[string]string{"keyword": "Acme", "source": "1"}},
		{action: "tianyancha.get_company_risk_detail", input: map[string]any{"riskId": float64(7), "riskType": float64(2)}, wantPath: "/services/v4/open/riskDetail", wantQuery: map[string]string{"id": "7", "type": "2"}},
		{action: "tianyancha.find_company_relationship_paths", input: map[string]any{"sourceCompanyName": "A", "targetCompanyName": "B", "relationshipTypes": []any{"investment"}}, wantPath: "/services/open/rela/shortPath/2.0", wantQuery: map[string]string{"nameFrom": "A", "nameTo": "B", "types": "INVEST"}},
		{action: "tianyancha.search_tenders", input: map[string]any{"keyword": "build", "noticeType": "result", "searchTypes": []any{"title"}}, wantPath: "/services/open/m/bids/search", wantQuery: map[string]string{"keyword": "build", "type": "4", "searchType": "1"}},
		{action: "tianyancha.list_company_news", input: map[string]any{"companyName": "Acme", "startDate": "2026-01-01"}, wantPath: "/services/open/ps/news/2.0", wantQuery: map[string]string{"name": "Acme", "startTime": "20260101"}},
		{action: "tianyancha.get_company_actual_control", input: map[string]any{"keyword": "Acme"}, wantPath: "/services/open/ic/actualControl/3.0", wantQuery: map[string]string{"keyword": "Acme"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTianyanchaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "tianyancha-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.action == "tianyancha.get_company_risk_detail" {
					_, _ = w.Write([]byte(`{"error_code":0,"result":{"dataList":[{"id":1}],"count":1,"type":2,"pn":1}}`))
					return
				}
				_, _ = w.Write([]byte(`{"error_code":0,"result":{"items":[{"id":1}],"total":1}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tianyanchaTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTianyanchaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTianyanchaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_code":300002,"reason":"tianyancha-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tianyancha.search_companies", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tianyancha.find_company_relationship_paths", Credentials: tianyanchaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tianyancha.search_companies", Credentials: tianyanchaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tianyancha-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tianyancha.unknown", Credentials: tianyanchaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
