package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tidbTestCredential = `{"publicKey":"tidb-public","privateKey":"tidb-secret"}`

func newTiDBTestExecutor(t *testing.T, handler http.HandlerFunc) *tidbExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &tidbExecutor{
		client: server.Client(),
		bases: map[string]string{
			"iam":               server.URL + "/iam",
			"starter_essential": server.URL + "/serverless",
			"dedicated":         server.URL + "/dedicated",
		},
	}
}

func TestTiDBActions(t *testing.T) {
	t.Parallel()

	digestOK := false
	executor := newTiDBTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("authorization")
		if !strings.HasPrefix(auth, "Digest ") {
			w.Header().Set("www-authenticate", `Digest realm="tidb", nonce="abc123", qop="auth", algorithm=MD5`)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"unauthorized"}`))
			return
		}
		if !strings.Contains(auth, `username="tidb-public"`) || !strings.Contains(auth, `response="`) {
			t.Errorf("authorization = %s", auth)
		}
		digestOK = true
		switch r.URL.Path {
		case "/iam/apikeys":
			_, _ = w.Write([]byte(`{"apiKeys":[{"name":"k1","accessKey":"ak1"}]}`))
		case "/iam/apikeys/ak1":
			_, _ = w.Write([]byte(`{"name":"k1","accessKey":"ak1","displayName":"Key 1"}`))
		case "/serverless/clusters/c1/branches":
			_, _ = w.Write([]byte(`{"branches":[{"branchId":"b1"}],"nextPageToken":"n2"}`))
		case "/dedicated/clusters:showNodeQuota":
			_, _ = w.Write([]byte(`{"componentQuotas":[{"component":"tidb"}]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tidb.list_api_keys", Credentials: tidbTestCredential,
	})
	if err != nil || len(out.(map[string]any)["apiKeys"].([]any)) != 1 {
		t.Fatalf("list_api_keys = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tidb.get_api_key", Credentials: tidbTestCredential,
		Input: map[string]any{"accessKey": "ak1"},
	})
	if err != nil || out.(map[string]any)["displayName"] != "Key 1" {
		t.Fatalf("get_api_key = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tidb.list_branches", Credentials: tidbTestCredential,
		Input: map[string]any{"clusterId": "c1"},
	})
	if err != nil || out.(map[string]any)["nextPageToken"] != "n2" {
		t.Fatalf("list_branches = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tidb.show_node_quota", Credentials: tidbTestCredential,
	})
	if err != nil || len(out.(map[string]any)["componentQuotas"].([]any)) != 1 {
		t.Fatalf("show_node_quota = %#v, %v", out, err)
	}
	if !digestOK {
		t.Fatal("digest challenge was not answered")
	}
}

func TestTiDBErrors(t *testing.T) {
	t.Parallel()

	executor := newTiDBTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad privateKey tidb-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tidb.list_api_keys", Credentials: tidbTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "tidb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credential := range []string{``, `not-json`, `{"publicKey":"p"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "tidb.list_api_keys", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tidb.list_clusters", Credentials: tidbTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tidb.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
