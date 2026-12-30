package marketing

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

func TestMauticActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastPath, lastQuery, lastBody string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if user, pass, ok := r.BasicAuth(); !ok || user != "user" || pass != "pass" {
			t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		switch r.URL.Path {
		case "/api/contacts":
			_, _ = io.WriteString(w, `{"contacts":[{"id":5}],"total":1}`)
		case "/api/contacts/5":
			_, _ = io.WriteString(w, `{"contact":{"id":5}}`)
		case "/api/contacts/new":
			_, _ = io.WriteString(w, `{"contact":{"id":6}}`)
		case "/api/contacts/5/edit":
			_, _ = io.WriteString(w, `{"contact":{"id":5}}`)
		case "/api/contacts/5/delete":
			_, _ = io.WriteString(w, `{"contact":{"id":5}}`)
		case "/api/segments":
			_, _ = io.WriteString(w, `{"lists":{"1":{"id":1}},"total":1}`)
		case "/api/segments/3/contact/5/add":
			_, _ = io.WriteString(w, `{"success":true}`)
		case "/api/segments/3/contact/5/remove":
			_, _ = io.WriteString(w, `{"success":false}`)
		case "/api/users/self":
			_, _ = io.WriteString(w, `{"user":{"id":7,"firstName":"A","lastName":"B","email":"a@example.com"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &mauticExecutor{client: server.Client()}
	credentials := `{"baseUrl":"` + server.URL + `","username":"user","password":"pass"}`
	ctx := marketingPrivateTestContext()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "mautic.list_contacts",
		Input:       map[string]any{"search": "acme", "publishedOnly": true, "limit": float64(10)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list contacts: %v", err)
	}
	if lastPath != "/api/contacts" || lastQuery != "limit=10&published=1&search=acme" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}
	if out.(map[string]any)["total"] != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "mautic.list_segments",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list segments: %v", err)
	}
	if segments := out.(map[string]any)["segments"].([]any); len(segments) != 1 {
		t.Fatalf("segments = %#v", segments)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "mautic.create_contact",
		Input:       map[string]any{"fields": map[string]any{"email": "a@example.com"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("create contact: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil || body["email"] != "a@example.com" {
		t.Fatalf("body = %q", lastBody)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "mautic.add_contact_to_segment",
		Input:       map[string]any{"segmentId": float64(3), "contactId": float64(5)},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("add to segment: %v", err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "mautic.remove_contact_from_segment",
		Input:       map[string]any{"segmentId": float64(3), "contactId": float64(5)},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "mautic.create_contact", Input: map[string]any{"fields": map[string]any{}}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "mautic.get_contact", Input: map[string]any{"contactId": float64(0)}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status = http.StatusUnauthorized
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "mautic.get_contact", Input: map[string]any{"contactId": float64(5)}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestMauticIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		_, _ = io.WriteString(w, `{"user":{"id":7}}`)
	}))
	t.Cleanup(server.Close)
	executor := &mauticExecutor{client: server.Client()}
	credentials := `{"baseUrl":"` + server.URL + `","username":"user","password":"pass"}`

	identity, err := executor.QueryIdentity(marketingPrivateTestContext(), credentials)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if want := "mautic:" + server.URL + "/api/:7"; identity != want {
		t.Fatalf("identity = %q, want %q", identity, want)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(marketingPrivateTestContext(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMauticBaseURLPolicy(t *testing.T) {
	t.Parallel()

	blocked := &mauticExecutor{}
	if _, err := blocked.normalizeBaseURL(context.Background(), "https://localhost"); err == nil {
		t.Fatal("loopback hostname must be rejected by default")
	}

	allowed := &mauticExecutor{}
	if got, err := allowed.normalizeBaseURL(marketingPrivateTestContext(), "https://localhost/"); err != nil || got != "https://localhost/api/" {
		t.Fatalf("normalizeBaseURL() = %q, %v", got, err)
	}
}
