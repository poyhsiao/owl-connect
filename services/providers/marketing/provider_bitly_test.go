package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bitlyTestCredentials = `{"apiKey":"test-token"}`

func newBitlyTestExecutor(t *testing.T, handler http.HandlerFunc) *bitlyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &bitlyExecutor{client: server.Client(), baseURL: server.URL}
}

func TestBitlyReadActions(t *testing.T) {
	t.Parallel()

	executor := newBitlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/user":
			_, _ = io.WriteString(w, `{"login":"acme","name":"Acme"}`)
		case "/groups":
			if r.URL.Query().Get("organization_guid") != "org-1" {
				t.Errorf("organization_guid = %q", r.URL.Query().Get("organization_guid"))
			}
			_, _ = io.WriteString(w, `{"groups":[{"guid":"g1"}]}`)
		case "/groups/g1":
			_, _ = io.WriteString(w, `{"guid":"g1","name":"Acme"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	user, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bitly.get_user", Credentials: bitlyTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_user: %v", err)
	}
	if user.(map[string]any)["user"].(map[string]any)["login"] != "acme" {
		t.Fatalf("user = %#v", user)
	}

	groups, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bitly.list_groups", Credentials: bitlyTestCredentials,
		Input: map[string]any{"organizationGuid": "org-1"},
	})
	if err != nil {
		t.Fatalf("list_groups: %v", err)
	}
	if len(groups.(map[string]any)["groups"].([]any)) != 1 {
		t.Fatalf("groups = %#v", groups)
	}

	group, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bitly.get_group", Credentials: bitlyTestCredentials,
		Input: map[string]any{"groupGuid": "g1"},
	})
	if err != nil {
		t.Fatalf("get_group: %v", err)
	}
	if group.(map[string]any)["group"].(map[string]any)["guid"] != "g1" {
		t.Fatalf("group = %#v", group)
	}
}

func TestBitlyWriteActions(t *testing.T) {
	t.Parallel()

	var bodies []map[string]any
	executor := newBitlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shorten" && r.URL.Path != "/bitlinks/bit.ly/abc" {
			t.Errorf("path = %s", r.URL.Path)
		}
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		if r.Method == http.MethodPatch {
			_, _ = io.WriteString(w, `{"id":"bit.ly/abc","title":"new"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"bit.ly/abc","link":"https://bit.ly/abc"}`)
	})

	shortened, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bitly.shorten_link", Credentials: bitlyTestCredentials,
		Input: map[string]any{"longUrl": "https://example.com/a", "domain": "bit.ly", "forceNewLink": true},
	})
	if err != nil {
		t.Fatalf("shorten_link: %v", err)
	}
	if shortened.(map[string]any)["bitlink"].(map[string]any)["id"] != "bit.ly/abc" {
		t.Fatalf("shortened = %#v", shortened)
	}
	if bodies[0]["long_url"] != "https://example.com/a" || bodies[0]["force_new_link"] != true {
		t.Fatalf("shorten body = %#v", bodies[0])
	}

	updated, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bitly.update_bitlink", Credentials: bitlyTestCredentials,
		Input: map[string]any{"bitlink": "bit.ly/abc", "title": "new"},
	})
	if err != nil {
		t.Fatalf("update_bitlink: %v", err)
	}
	if updated.(map[string]any)["bitlink"].(map[string]any)["title"] != "new" {
		t.Fatalf("updated = %#v", updated)
	}
	if bodies[1]["title"] != "new" {
		t.Fatalf("update body = %#v", bodies[1])
	}
}

func TestBitlyInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBitlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"missing group", "bitly.get_group", map[string]any{}},
		{"missing long url", "bitly.shorten_link", map[string]any{}},
		{"missing bitlink", "bitly.get_bitlink", map[string]any{}},
		{"update without fields", "bitly.update_bitlink", map[string]any{"bitlink": "bit.ly/abc"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Credentials: bitlyTestCredentials, Input: test.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBitlyUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad token"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"errors":[{"message":"bad url"}]}`, "provider_error", http.StatusBadRequest},
		{http.StatusNotFound, `{"message":"missing"}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newBitlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "bitly.get_user", Credentials: bitlyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBitlyCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBitlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "bitly.get_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBitlyUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBitlyExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bitly.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
