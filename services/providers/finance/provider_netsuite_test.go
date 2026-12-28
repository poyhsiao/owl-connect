package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func netsuiteTestServer(t *testing.T, unauthorized bool) (*netsuiteExecutor, *[]string) {
	t.Helper()
	var seen []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if !strings.HasPrefix(r.Header.Get("authorization"), "OAuth realm=") ||
			!strings.Contains(r.Header.Get("authorization"), "oauth_signature_method=\"HMAC-SHA256\"") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if unauthorized {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"o:errorDetails":[{"detail":"invalid token secret"}]}`))
			return
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			w.Header().Set("Location", "/services/rest/record/v1/customer/42")
			if strings.Contains(r.URL.Path, "suiteql") {
				_, _ = w.Write([]byte(`{"items":[{"id":"42"}],"hasMore":false,"totalResults":1}`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/customer/42") {
			_, _ = w.Write([]byte(`{"id":"42","companyName":"Acme"}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"42"}],"count":1,"offset":0,"hasMore":false,"totalResults":1}`))
	})
	executor := NewNetsuiteExecutor()
	executor.client = server.Client()
	executor.restBase = server.URL

	return executor, &seen
}

func TestNetsuiteCustomCredentialActions(t *testing.T) {
	t.Parallel()
	executor, seen := netsuiteTestServer(t, false)
	credentials := `{"accountId":"ACCT_123","consumerKey":"ck","consumerSecret":"cs","tokenId":"ti","tokenSecret":"ts"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "netsuite.run_suiteql", Input: map[string]any{"query": "SELECT * FROM customer", "limit": 10}, Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["items"].([]any)[0].(map[string]any)["id"] != "42" {
		t.Fatalf("run_suiteql = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "netsuite.list_records", Input: map[string]any{"recordType": "customer", "limit": 5, "offset": 0}, Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["records"].(map[string]any)["totalResults"].(int) != 1 {
		t.Fatalf("list_records = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "netsuite.get_record", Input: map[string]any{"recordType": "customer", "recordId": "42"}, Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["record"].(map[string]any)["companyName"] != "Acme" {
		t.Fatalf("get_record = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "netsuite.create_record", Input: map[string]any{"recordType": "customer", "body": map[string]any{"companyName": "Acme"}}, Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["ok"] != true || out.(map[string]any)["location"] == "" {
		t.Fatalf("create_record = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "netsuite.update_record", Input: map[string]any{"recordType": "customer", "recordId": "42", "body": map[string]any{"companyName": "Acme 2"}}, Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["ok"] != true {
		t.Fatalf("update_record = %#v, %v", out, err)
	}
	if len(*seen) != 5 {
		t.Fatalf("seen = %v", *seen)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "netsuite.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "netsuite.get_record", Input: map[string]any{"recordType": "customer"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	for _, bad := range []string{"", "not-json", `{"accountId":"ACCT_123"}`, `{"accountId":"https://acct.suitetalk.api.netsuite.com","consumerKey":"ck","consumerSecret":"cs","tokenId":"ti","tokenSecret":"ts"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "netsuite.list_records", Input: map[string]any{"recordType": "customer"}, Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestNetsuiteUpstreamErrorRedaction(t *testing.T) {
	t.Parallel()
	executor, _ := netsuiteTestServer(t, true)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "netsuite.list_records",
		Input:       map[string]any{"recordType": "customer"},
		Credentials: `{"accountId":"ACCT_123","consumerKey":"ck","consumerSecret":"cs","tokenId":"ti","tokenSecret":"ts"}`,
	})
	if err == nil || strings.Contains(err.Error(), "invalid token secret") || strings.Contains(err.Error(), "cs") {
		t.Fatalf("upstream error/redaction failed: %v", err)
	}
}
