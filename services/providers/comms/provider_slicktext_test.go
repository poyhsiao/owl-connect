package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const slicktextTestCredentials = `{"apiKey":"slicktext-secret"}`

func newSlicktextTestExecutor(t *testing.T, handler http.HandlerFunc) *slicktextExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSlicktextExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSlicktextActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotAuth, gotQuery, gotBody string
	executor := newSlicktextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		if gotPath == "/brands" {
			_, _ = w.Write([]byte(`{"brand_id":7,"name":"Brand"}`))
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"contact_id":11}`))
	})

	for _, tc := range []struct {
		action, method, path string
		input                map[string]any
	}{
		{"slicktext.get_brand", http.MethodGet, "/brands", nil},
		{"slicktext.list_contacts", http.MethodGet, "/brands/7/contacts", map[string]any{"limit": float64(10)}},
		{"slicktext.get_contact", http.MethodGet, "/brands/7/contacts/11", map[string]any{"contact_id": "11"}},
		{"slicktext.create_contact", http.MethodPost, "/brands/7/contacts", map[string]any{"mobile_number": "15551234567"}},
		{"slicktext.update_contact", http.MethodPut, "/brands/7/contacts/11", map[string]any{"contact_id": "11", "first_name": "A"}},
		{"slicktext.delete_contact", http.MethodDelete, "/brands/7/contacts/11", map[string]any{"contact_id": "11"}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: slicktextTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer slicktext-secret" {
			t.Fatalf("%s got %s %s auth=%s", tc.action, gotMethod, gotPath, gotAuth)
		}
		if out == nil {
			t.Fatalf("%s out=nil", tc.action)
		}
		if tc.action == "slicktext.list_contacts" && !strings.Contains(gotQuery, "limit=10") {
			t.Fatalf("query=%s", gotQuery)
		}
		if tc.action == "slicktext.create_contact" && !strings.Contains(gotBody, "15551234567") {
			t.Fatalf("body=%s", gotBody)
		}
	}
}

func TestSlicktextValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSlicktextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/brands" {
			_, _ = w.Write([]byte(`{"brand_id":7,"name":"Brand"}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"bad input"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slicktext.get_contact", Credentials: slicktextTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	bad := newSlicktextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad slicktext-secret"}`))
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slicktext.get_brand", Credentials: slicktextTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "slicktext-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "slicktext.get_brand", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "slicktext.unknown", Credentials: slicktextTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
