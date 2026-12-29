package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jsonbinTestCredentials = `{"apiKey":"secret"}`

func newJsonbinTestExecutor(t *testing.T, handler http.HandlerFunc) *JsonbinExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &JsonbinExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJsonbinActions(t *testing.T) {
	t.Parallel()

	executor := newJsonbinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Master-Key"); got != "secret" {
			t.Errorf("X-Master-Key = %q", got)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/b":
			if r.Header.Get("X-Bin-Name") != "config" {
				t.Errorf("X-Bin-Name = %q", r.Header.Get("X-Bin-Name"))
			}
			_, _ = w.Write([]byte(`{"metadata":{"id":"b1"},"record":{"hello":"world"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/b/b1":
			if r.URL.Query().Get("version") != "v1" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"metadata":{"id":"b1"},"record":{"hello":"world"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/b/b1":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["hello"] != "new" {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"metadata":{"id":"b1"},"record":{"hello":"new"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/b/b1":
			_, _ = w.Write([]byte(`{"metadata":{"deleted":true}}`))
		default:
			t.Errorf("request = %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jsonbin.create_bin", Credentials: jsonbinTestCredentials,
		Input: map[string]any{"record": map[string]any{"hello": "world"}, "name": "config"},
	})
	if err != nil || out.(map[string]any)["record"].(map[string]any)["hello"] != "world" {
		t.Fatalf("create_bin = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jsonbin.read_bin", Credentials: jsonbinTestCredentials,
		Input: map[string]any{"binId": "b1", "version": "v1"},
	})
	if err != nil || out.(map[string]any)["metadata"].(map[string]any)["id"] != "b1" {
		t.Fatalf("read_bin = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jsonbin.update_bin", Credentials: jsonbinTestCredentials,
		Input: map[string]any{"binId": "b1", "record": map[string]any{"hello": "new"}},
	})
	if err != nil || out.(map[string]any)["record"].(map[string]any)["hello"] != "new" {
		t.Fatalf("update_bin = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jsonbin.delete_bin", Credentials: jsonbinTestCredentials,
		Input: map[string]any{"binId": "b1"},
	})
	if err != nil || out.(map[string]any)["metadata"].(map[string]any)["deleted"] != true {
		t.Fatalf("delete_bin = %#v, %v", out, err)
	}
}

func TestJsonbinValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJsonbinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"master secret rejected"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "jsonbin.create_bin", Credentials: jsonbinTestCredentials},
		{ActionID: "jsonbin.read_bin", Credentials: jsonbinTestCredentials},
		{ActionID: "jsonbin.read_bin", Credentials: jsonbinTestCredentials, Input: map[string]any{"binId": "a/b"}},
		{ActionID: "jsonbin.update_bin", Credentials: jsonbinTestCredentials, Input: map[string]any{"binId": "b1"}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jsonbin.create_bin", Credentials: credentials,
			Input: map[string]any{"record": map[string]any{}},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jsonbin.read_bin", Credentials: jsonbinTestCredentials,
		Input: map[string]any{"binId": "b1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jsonbin.unknown", Credentials: jsonbinTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
