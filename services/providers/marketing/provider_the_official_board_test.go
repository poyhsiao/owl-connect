package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const theOfficialBoardTestCredentials = `{"apiKey":"board-secret"}`

func newTheOfficialBoardTestExecutor(t *testing.T, handler http.HandlerFunc) *theOfficialBoardExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTheOfficialBoardExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTheOfficialBoardActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "the_official_board.search_companies", input: map[string]any{"companyName": "Acme"}, wantPath: "/company/search", wantQuery: map[string]string{"companyName": "Acme"}},
		{action: "the_official_board.get_company_org_chart", input: map[string]any{"id": "c1"}, wantPath: "/company/orgchart", wantQuery: map[string]string{"id": "c1"}},
		{action: "the_official_board.search_executives", input: map[string]any{"name": "Ada"}, wantPath: "/executive/search", wantQuery: map[string]string{"name": "Ada"}},
		{action: "the_official_board.find_executive", input: map[string]any{"email": "ada@example.com"}, wantPath: "/executive/exact-search", wantQuery: map[string]string{"email": "ada@example.com"}},
		{action: "the_official_board.get_executive_biography", input: map[string]any{"bioId": "b1"}, wantPath: "/executive/biography", wantQuery: map[string]string{"bioID": "b1"}},
		{action: "the_official_board.list_direct_colleagues", input: map[string]any{"bioId": "b1"}, wantPath: "/executive/direct-colleagues", wantQuery: map[string]string{"bioID": "b1"}},
		{action: "the_official_board.list_recent_org_chart_news", input: map[string]any{"id": "c1"}, wantPath: "/orgchart/recent-news", wantQuery: map[string]string{"id": "c1"}},
		{action: "the_official_board.list_watchlist_changes", input: map[string]any{"page": float64(2)}, wantPath: "/orgchart/watch", wantQuery: map[string]string{"page": "2"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTheOfficialBoardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("token"); got != "board-secret" {
					t.Errorf("token = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"result":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: theOfficialBoardTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)["result"]; !ok {
				t.Fatalf("output = %v", out)
			}
		})
	}
}

func TestTheOfficialBoardValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTheOfficialBoardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"board-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_official_board.search_companies", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_official_board.find_executive", Credentials: theOfficialBoardTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_official_board.search_companies", Credentials: theOfficialBoardTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "board-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_official_board.unknown", Credentials: theOfficialBoardTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
