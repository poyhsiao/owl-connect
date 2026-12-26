package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sanityTestCredentials = `{"apiKey":"sanity-secret","values":{"projectId":"Abc123"}}`

func newSanityTestExecutor(t *testing.T, handler http.HandlerFunc) *sanityExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSanityExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSanityActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantBody string
	}{
		{
			action: "sanity.query_documents",
			input: map[string]any{
				"dataset": "production", "query": "*[_type == $type]", "params": map[string]any{"type": "post"},
				"perspective": "published", "returnQuery": true,
			},
			wantPath: "/data/query/production",
			wantBody: `{"params":{"type":"post"},"query":"*[_type == $type]"}`,
		},
		{
			action:   "sanity.get_documents",
			input:    map[string]any{"dataset": "production", "documentIds": []any{"a", "b"}, "includeAllVersions": true},
			wantPath: "/data/doc/production/a,b",
		},
		{
			action:   "sanity.mutate_documents",
			input:    map[string]any{"dataset": "production", "mutations": []any{map[string]any{"create": map[string]any{"_id": "a"}}}, "dryRun": true},
			wantPath: "/data/mutate/production",
			wantBody: `{"mutations":[{"create":{"_id":"a"}}]}`,
		},
	}

	for _, tc := range cases {
		executor := newSanityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != tc.wantPath {
				t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer sanity-secret" {
				t.Errorf("authorization = %s", got)
			}
			if tc.wantBody != "" {
				raw, _ := io.ReadAll(r.Body)
				var got, want any
				if err := json.Unmarshal(raw, &got); err != nil {
					t.Errorf("decode body: %v", err)
				}
				_ = json.Unmarshal([]byte(tc.wantBody), &want)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body = %s, want %s", raw, tc.wantBody)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":[{"_id":"a"}]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: sanityTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result := out.(map[string]any)["result"]; result == nil {
			t.Fatalf("%s response = %#v", tc.action, out)
		}
	}
}

func TestSanityValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSanityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"description":"bad query sanity-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sanity.query_documents", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sanity.query_documents", Credentials: `{"apiKey":"k","values":{"projectId":"-bad-"}}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sanity.query_documents", Credentials: sanityTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sanity.mutate_documents", Credentials: sanityTestCredentials,
		Input: map[string]any{"dataset": "production", "mutations": []any{}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sanity.query_documents", Credentials: sanityTestCredentials,
		Input: map[string]any{"dataset": "production", "query": "*"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sanity-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sanity.unknown", Credentials: sanityTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
