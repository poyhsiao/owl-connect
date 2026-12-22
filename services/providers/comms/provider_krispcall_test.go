package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKrispcallActions(t *testing.T) {
	t.Parallel()
	var tokenForm map[string][]string
	var lastPath, lastQuery, lastBody, authorization string
	apiStatus := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
			}
			tokenForm = r.PostForm
			_, _ = io.WriteString(w, `{"access_token":"jwt-token"}`)
			return
		}
		lastPath, lastQuery, authorization = r.URL.Path, r.URL.RawQuery, r.Header.Get("authorization")
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if apiStatus != http.StatusOK {
			w.WriteHeader(apiStatus)
			_, _ = io.WriteString(w, `{"detail":"boom"}`)
			return
		}
		switch {
		case r.URL.Path == "/api/v1/workspace":
			_, _ = io.WriteString(w, `{"data":{"id":"w1","title":"Acme","kyc_verified":true},"metadata":{"size":1}}`)
		case r.URL.Path == "/api/v1/contacts" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":"c1","tags":["a"],"blocked":false}],"metadata":{"size":1,"page":2,"total_count":1}}`)
		case r.URL.Path == "/api/v1/contacts" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"id":"c2","contact":"123"}}`)
		case r.URL.Path == "/api/v1/contacts/c1":
			_, _ = io.WriteString(w, `{"data":{"id":"c1","contact":"123"}}`)
		case r.URL.Path == "/api/v1/workspace/members":
			_, _ = io.WriteString(w, `{"data":[{"id":"m1","workspace":{"id":"w1"}}],"metadata":null}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &krispcallExecutor{client: server.Client(), apiURL: server.URL, tokenURL: server.URL + "/token"}
	credentials := `{"clientId":"id","clientSecret":"secret"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "krispcall.get_workspace", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("get workspace: %v", err)
	}
	if tokenForm["grant_type"][0] != "client_credentials" || tokenForm["client_id"][0] != "id" {
		t.Fatalf("token form = %v", tokenForm)
	}
	if authorization != "JWT jwt-token" {
		t.Fatalf("authorization = %q", authorization)
	}
	workspace := out.(map[string]any)["workspace"].(map[string]any)
	if workspace["id"] != "w1" || workspace["kycVerified"] != true {
		t.Fatalf("workspace = %#v", workspace)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "krispcall.list_contacts",
		Input:       map[string]any{"page": float64(2), "size": float64(5)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list contacts: %v", err)
	}
	if lastPath != "/api/v1/contacts" || lastQuery != "page=2&size=5" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}
	contacts := out.(map[string]any)["contacts"].([]any)
	first := contacts[0].(map[string]any)
	if first["id"] != "c1" || first["blocked"] != false || len(first["tags"].([]any)) != 1 {
		t.Fatalf("contact = %#v", first)
	}
	metadata := out.(map[string]any)["metadata"].(map[string]any)
	if metadata["totalCount"] != int64(1) {
		t.Fatalf("metadata = %#v", metadata)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "krispcall.create_contact", Input: map[string]any{"name": "x"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "krispcall.create_contact",
		Input:       map[string]any{"contact": "123", "tags": []any{"a", "b"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("create contact: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	if body["contact"] != "123" || len(body["tags"].([]any)) != 2 {
		t.Fatalf("body = %#v", body)
	}

	apiStatus = http.StatusUnauthorized
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "krispcall.get_contact", Input: map[string]any{"id": "c1"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestKrispcallIdentityAndTokenErrors(t *testing.T) {
	t.Parallel()
	tokenStatus := http.StatusOK
	apiStatus := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if tokenStatus != http.StatusOK {
				w.WriteHeader(tokenStatus)
				_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"jwt-token"}`)
			return
		}
		if apiStatus != http.StatusOK {
			w.WriteHeader(apiStatus)
			_, _ = io.WriteString(w, `{"detail":"nope"}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"id":"w1"}}`)
	}))
	t.Cleanup(server.Close)
	executor := &krispcallExecutor{client: server.Client(), apiURL: server.URL, tokenURL: server.URL + "/token"}
	credentials := `{"clientId":"id","clientSecret":"secret"}`

	if _, err := executor.QueryIdentity(context.Background(), credentials); err != nil {
		t.Fatalf("identity: %v", err)
	}

	tokenStatus = http.StatusUnauthorized
	_, err := executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	tokenStatus = http.StatusOK
	apiStatus = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
