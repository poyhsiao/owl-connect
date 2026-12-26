package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const seatableTestCredentials = `{"apiKey":"st-secret","values":{"serverUrl":"https://cloud.seatable.io"}}`

type seatableTestTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (t seatableTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if clone.URL.Host == "cloud.seatable.io" {
		clone.URL.Scheme = t.target.Scheme
		clone.URL.Host = t.target.Host
		clone.Host = t.target.Host
	}
	return t.base.RoundTrip(clone)
}

func newSeaTableTestExecutor(t *testing.T, handler http.HandlerFunc) *seatableExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	target, _ := url.Parse(server.URL)
	return &seatableExecutor{client: &http.Client{Transport: seatableTestTransport{target: target, base: server.Client().Transport}}}
}

func TestSeaTableActions(t *testing.T) {
	t.Parallel()

	executor := newSeaTableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2.1/dtable/app-access-token/":
			if r.Header.Get("Authorization") != "Bearer st-secret" {
				t.Errorf("token request auth = %s", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"access_token":"base-token","dtable_uuid":"base-1","dtable_server":"https://cloud.seatable.io"}`))
		case "/api/v2/dtables/base-1/metadata/":
			_, _ = w.Write([]byte(`{"tables":[{"name":"Table 1"}]}`))
		case "/api/v2/dtables/base-1/rows/":
			if r.Header.Get("Authorization") != "Bearer base-token" {
				t.Errorf("rows auth = %s", r.Header.Get("Authorization"))
			}
			switch r.Method {
			case http.MethodGet:
				if r.URL.Query().Get("table_name") != "Table 1" {
					t.Errorf("query = %s", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(`{"rows":[{"_id":"r1"}]}`))
			case http.MethodPost:
				_, _ = w.Write([]byte(`{"inserted_row_count":1,"row_ids":["r2"],"first_row":{"_id":"r2"}}`))
			case http.MethodPut:
				_, _ = w.Write([]byte(`{"success":true}`))
			case http.MethodDelete:
				_, _ = w.Write([]byte(`{"success":true}`))
			}
		case "/api/v2/dtables/base-1/rows/r1/":
			_, _ = w.Write([]byte(`{"row":{"_id":"r1"}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"seatable.get_metadata", nil, "metadata"},
		{"seatable.list_rows", map[string]any{"tableName": "Table 1", "convertKeys": true}, "rows"},
		{"seatable.get_row", map[string]any{"tableName": "Table 1", "rowId": "r1"}, "row"},
		{"seatable.append_rows", map[string]any{"tableName": "Table 1", "rows": []any{map[string]any{"Name": "A"}}}, "insertedRowCount"},
		{"seatable.update_rows", map[string]any{"tableName": "Table 1", "updates": []any{map[string]any{"rowId": "r1", "row": map[string]any{"Name": "B"}}}}, "success"},
		{"seatable.delete_rows", map[string]any{"tableName": "Table 1", "rowIds": []any{"r1"}}, "success"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: seatableTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s = %#v", tc.action, out)
		}
	}
}

func TestSeaTableValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSeaTableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_message":"bad st-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "seatable.get_metadata", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "seatable.get_metadata", Credentials: `{"apiKey":"st-secret","values":{"serverUrl":"http://localhost"}}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "seatable.get_metadata", Credentials: seatableTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "st-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "seatable.unknown", Credentials: seatableTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
