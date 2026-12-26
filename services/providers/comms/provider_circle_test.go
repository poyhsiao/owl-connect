package comms

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const circleTestCredentials = `{"apiKey":"secret"}`

func newCircleTestExecutor(t *testing.T, handler http.HandlerFunc) *circleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCircleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCircleReadActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var memberQuery, postQuery, spaceQuery url.Values
	executor := newCircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/community":
			_, _ = io.WriteString(w, `{"id":1,"name":" Acme ","slug":"acme","is_private":true}`)
		case "/community_members":
			memberQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"records":[{"id":10,"user_id":2,"name":"Ada"}],"page":1,"per_page":20,"has_next_page":true,"count":1,"page_count":2}`)
		case "/community_members/10":
			_, _ = io.WriteString(w, `{"id":10,"email":"ada@example.com"}`)
		case "/posts":
			postQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"records":[{"id":7,"name":"Hello","comments_count":3}]}`)
		case "/posts/7":
			_, _ = io.WriteString(w, `{"id":7,"name":"Hello"}`)
		case "/space_groups":
			spaceQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"records":[{"id":3,"name":"Group"}]}`)
		case "/space_groups/3":
			_, _ = io.WriteString(w, `{"id":3,"slug":"group"}`)
		case "/space_members":
			if r.URL.Query().Get("space_id") != "3" {
				t.Errorf("space_id = %q", r.URL.Query().Get("space_id"))
			}
			_, _ = io.WriteString(w, `{"records":[{"id":9,"space_id":3,"community_member":{"id":10,"name":"Ada"}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		check  func(t *testing.T, out any)
	}{
		{"circle.get_community", nil, func(t *testing.T, out any) {
			community := out.(map[string]any)["community"].(map[string]any)
			if community["id"] != 1 || community["name"] != "Acme" || community["is_private"] != true {
				t.Fatalf("community = %#v", community)
			}
			if _, ok := community["locale"]; !ok || community["locale"] != nil {
				t.Fatalf("community locale = %#v", community["locale"])
			}
		}},
		{"circle.list_community_members", map[string]any{"page": 2, "per_page": 20, "status": "active", "member_tag_ids": []any{4, 5}}, func(t *testing.T, out any) {
			result := out.(map[string]any)
			pagination := result["pagination"].(map[string]any)
			if pagination["page"] != 1 || pagination["per_page"] != 20 || pagination["has_next_page"] != true || pagination["page_count"] != 2 {
				t.Fatalf("pagination = %#v", pagination)
			}
			if len(result["members"].([]map[string]any)) != 1 {
				t.Fatalf("members = %#v", result["members"])
			}
		}},
		{"circle.get_community_member", map[string]any{"id": 10}, func(t *testing.T, out any) {
			if out.(map[string]any)["member"].(map[string]any)["email"] != "ada@example.com" {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"circle.list_posts", map[string]any{"space_id": 3, "space_group_id": 4, "status": "published", "search_text": "go", "sort": "latest"}, func(t *testing.T, out any) {
			if len(out.(map[string]any)["posts"].([]map[string]any)) != 1 {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"circle.get_post", map[string]any{"id": 7}, nil},
		{"circle.list_space_groups", map[string]any{"name": "Group"}, nil},
		{"circle.get_space_group", map[string]any{"id": 3}, nil},
		{"circle.list_space_members", map[string]any{"space_id": 3, "status": "active"}, func(t *testing.T, out any) {
			member := out.(map[string]any)["space_members"].([]map[string]any)[0]
			nested := member["community_member"].(map[string]any)
			if nested["name"] != "Ada" || nested["raw"].(map[string]any)["id"] != float64(10) {
				t.Fatalf("member = %#v", member)
			}
		}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: circleTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if tc.check != nil {
			tc.check(t, out)
		}
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if memberQuery.Get("page") != "2" || memberQuery.Get("per_page") != "20" || memberQuery.Get("status") != "active" || memberQuery.Get("member_tag_ids") != "4,5" {
		t.Fatalf("member query = %#v", memberQuery)
	}
	if postQuery.Get("space_id") != "3" || postQuery.Get("space_group_id") != "4" || postQuery.Get("search_text") != "go" || postQuery.Get("sort") != "latest" {
		t.Fatalf("post query = %#v", postQuery)
	}
	if spaceQuery.Get("name") != "Group" {
		t.Fatalf("space query = %#v", spaceQuery)
	}
}

func TestCircleMetadataPagination(t *testing.T) {
	t.Parallel()

	executor := newCircleTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"records":[{"id":10}],"metadata":{"page":2,"per_page":20,"has_next_page":true,"count":40,"page_count":2}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "circle.list_community_members", Credentials: circleTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_community_members: %v", err)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["page"] != 2 || pagination["per_page"] != 20 || pagination["has_next_page"] != true || pagination["count"] != 40 || pagination["page_count"] != 2 {
		t.Fatalf("pagination = %#v", pagination)
	}
}

func TestCircleInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newCircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "circle.get_community_member", Input: map[string]any{}},
		{ActionID: "circle.get_post", Input: map[string]any{"id": 0}},
		{ActionID: "circle.list_space_members"},
		{ActionID: "circle.list_posts", Input: map[string]any{"page": 0}},
		{ActionID: "circle.list_community_members", Input: map[string]any{"member_tag_ids": []any{"x"}}},
	} {
		request.Credentials = circleTestCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "circle.unknown", Credentials: circleTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestCircleUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "provider_error", http.StatusNotFound},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"invalid payload", http.StatusOK, `[]`, "provider_error", http.StatusBadGateway},
		{"invalid record", http.StatusOK, `{"records":[1]}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newCircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			action := "circle.get_community"
			input := map[string]any(nil)
			if tc.name == "invalid record" {
				action = "circle.list_posts"
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Input: input, Credentials: circleTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestCircleCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "circle.get_community", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := NewCircleProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/community", Credentials: "not json"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}

func TestCircleRedactsRawAPIKey(t *testing.T) {
	t.Parallel()

	const secret = "circle-secret-token"
	credentials := `{"apiKey":"` + secret + `"}`
	assertRedacted := func(t *testing.T, text string) {
		t.Helper()
		if strings.Contains(text, secret) || !strings.Contains(text, "[REDACTED]") {
			t.Fatalf("raw API key leaked in %q", text)
		}
	}

	for _, tc := range []struct {
		name string
		body string
	}{
		{"raw token", `{"message":"bad ` + secret + `"}`},
		{"bearer value", `{"message":"bad Bearer ` + secret + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newCircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "circle.get_community", Credentials: credentials,
			})
			var runtimeError *contract.RuntimeError
			if !errors.As(err, &runtimeError) {
				t.Fatalf("error = %v, want a contract.RuntimeError", err)
			}
			assertRedacted(t, runtimeError.Message)
		})
	}

	t.Run("transport error", func(t *testing.T) {
		t.Parallel()
		executor := NewCircleExecutor()
		executor.client = &http.Client{Transport: &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				return nil, errors.New("dial failed: " + secret)
			},
		}}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "circle.get_community", Credentials: credentials,
		})
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) {
			t.Fatalf("error = %v, want a contract.RuntimeError", err)
		}
		assertRedacted(t, runtimeError.Message)
	})
}
