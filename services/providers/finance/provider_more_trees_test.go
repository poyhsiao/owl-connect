package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const moreTreesTestCredentials = `{"apiKey":"mt-api","accountCode":"TL14MD","publicValidationKey":"mt-validation"}`

func newMoreTreesTestExecutor(t *testing.T, handler http.HandlerFunc) *moreTreesExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMoreTreesExecutor()
	executor.client = server.Client()
	executor.accountOrigin, executor.projectOrigin, executor.transactionOrigin = server.URL, server.URL, server.URL

	return executor
}

func TestMoreTreesActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotKey string
	var gotBody map[string]any
	executor := newMoreTreesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("x-api-key")
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	cases := []struct {
		action, method, path, key string
		input                     map[string]any
	}{
		{"more_trees.get_account", http.MethodGet, "/user-management-api/external/accounts/TL14MD", "mt-api", map[string]any{}},
		{"more_trees.get_forest", http.MethodGet, "/user-management-api/external/forest/forest-a", "", map[string]any{"forestSlugOrAccountCode": "forest-a"}},
		{"more_trees.list_projects", http.MethodGet, "/project-management-api/external/projects", "mt-validation", map[string]any{}},
		{"more_trees.plant_trees", http.MethodPost, "/transaction-management-api/external/plant", "mt-api", map[string]any{"plantForOthers": false, "quantity": float64(3)}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: moreTreesTestCredentials,
			}); err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != tc.key {
				t.Errorf("got %s %s key=%q, want %s %s key=%q", gotMethod, gotPath, gotKey, tc.method, tc.path, tc.key)
			}
			if tc.action == "more_trees.plant_trees" && (gotBody["quantity"] != float64(3) || gotBody["payment_account_code"] != "TL14MD") {
				t.Errorf("body=%#v", gotBody)
			}
		})
	}
}

func TestMoreTreesValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMoreTreesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"bad mt-api / mt-validation"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "more_trees.plant_trees",
		Input:       map[string]any{"plantForOthers": false},
		Credentials: moreTreesTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "more_trees.plant_trees",
		Input: map[string]any{
			"plantForOthers": true, "recipients": []any{map[string]any{"email": "a@example.com", "accountCode": "TL14MD"}},
		},
		Credentials: moreTreesTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "more_trees.get_account", Credentials: `{"apiKey":"mt-api"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "more_trees.unknown", Credentials: moreTreesTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "more_trees.get_account", Credentials: moreTreesTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mt-api") || strings.Contains(err.Error(), "mt-validation") {
		t.Fatalf("secret leaked: %v", err)
	}
}
