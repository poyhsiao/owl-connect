package security

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestBitwardenActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	clientError := false
	var lastPath, lastQuery, lastAuth string
	var form map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastAuth = r.URL.Path, r.URL.RawQuery, r.Header.Get("authorization")
		if r.URL.Path == "/connect/token" {
			if err := r.ParseForm(); err != nil {
				t.Errorf("form: %v", err)
			}
			form = r.PostForm
			if clientError {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"bad key"}`)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"token"}`)
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		switch {
		case r.URL.Path == "/public/collections":
			_, _ = io.WriteString(w, `{"data":[{"id":"c1"}],"continuationToken":"next"}`)
		case r.URL.Path == "/public/collections/c1":
			_, _ = io.WriteString(w, `{"id":"c1","name":"Collection"}`)
		case r.URL.Path == "/public/groups/g1/member-ids":
			_, _ = io.WriteString(w, `["u1","u2"]`)
		case r.URL.Path == "/public/events":
			_, _ = io.WriteString(w, `{"data":[{"type":1000}],"continuationToken":"next"}`)
		case r.URL.Path == "/public/policies/1":
			_, _ = io.WriteString(w, `{"id":"1","enabled":true}`)
		case r.URL.Path == "/public/organization/subscription":
			_, _ = io.WriteString(w, `{"plan":"enterprise","seats":10}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &bitwardenExecutor{client: server.Client(), apiURL: server.URL, identityURL: server.URL}
	credentials := `{"clientId":"cid","clientSecret":"secret","region":"eu"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bitwarden.list_collections", Input: map[string]any{"continuationToken": "cursor"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("list collections: %v", err)
	}
	if lastPath != "/public/collections" || lastQuery != "continuationToken=cursor" || lastAuth != "Bearer token" {
		t.Fatalf("request = %s?%s auth=%q", lastPath, lastQuery, lastAuth)
	}
	if form["grant_type"][0] != "client_credentials" || form["scope"][0] != "api.organization" {
		t.Fatalf("form = %v", form)
	}
	if out.(map[string]any)["continuationToken"] != "next" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bitwarden.get_collection", Input: map[string]any{"id": "c1"}, Credentials: credentials}); err != nil {
		t.Fatalf("get collection: %v", err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bitwarden.get_group_member_ids", Input: map[string]any{"id": "g1"}, Credentials: credentials})
	if err != nil || len(out.(map[string]any)["memberIds"].([]any)) != 2 {
		t.Fatalf("ids = %#v, %v", out, err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bitwarden.get_subscription", Input: map[string]any{}, Credentials: credentials}); err != nil {
		t.Fatalf("subscription: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bitwarden.get_policy", Input: map[string]any{"type": float64(1)}, Credentials: credentials}); err != nil {
		t.Fatalf("policy: %v", err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bitwarden.get_policy", Input: map[string]any{"type": "1"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bitwarden.list_collections", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	clientError = true
	_, err = executor.QueryIdentity(ctx, credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "bitwarden.list_collections", Input: map[string]any{}, Credentials: `{"clientId":"cid","clientSecret":"secret","region":"mars"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestBitwardenIdentity(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"token"}`)
	}))
	t.Cleanup(server.Close)
	executor := &bitwardenExecutor{client: server.Client(), apiURL: server.URL, identityURL: server.URL}

	identity, err := executor.QueryIdentity(context.Background(), `{"clientId":"cid","clientSecret":"secret","region":"us"}`)
	if err != nil || identity != "cid" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
}
