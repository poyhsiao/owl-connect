package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const botStarTestCredentials = `{"apiKey":"botstar_token"}`

type botStarTestServer struct {
	executor *botStarExecutor
	method   string
	path     string
	query    string
	body     string
	status   int
	response string
}

func newBotStarTestServer(t *testing.T) *botStarTestServer {
	t.Helper()

	state := &botStarTestServer{status: http.StatusOK, response: `{"status":"success","id":"x"}`}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		state.method, state.path, state.query = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		state.body = string(raw)
		w.WriteHeader(state.status)
		_, _ = io.WriteString(w, state.response)
	})
	state.executor = &botStarExecutor{client: server.Client(), baseURL: server.URL}

	return state
}

func botStarExecute(t *testing.T, executor *botStarExecutor, action string, input map[string]any) (any, error) {
	t.Helper()

	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: botStarTestCredentials,
	})
}

func TestBotStarActions(t *testing.T) {
	t.Parallel()
	server := newBotStarTestServer(t)

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  url.Values
		body   map[string]any
	}{
		{"list_bots", map[string]any{}, http.MethodGet, "/bots/", nil, nil},
		{"create_bot", map[string]any{"name": "Support"}, http.MethodPost, "/bots/", nil, map[string]any{"name": "Support"}},
		{"get_bot", map[string]any{"botId": "b 1"}, http.MethodGet, "/bots/b%201", nil, nil},
		{"list_bot_attributes", map[string]any{"botId": "b1", "env": "live"}, http.MethodGet, "/bots/b1/attributes", url.Values{"env": {"live"}}, nil},
		{"create_bot_attribute", map[string]any{"botId": "b1", "env": "draft", "name": "plan", "data_type": "string", "localizedValues": map[string]any{"value_es": "hola"}}, http.MethodPost, "/bots/b1/attributes", url.Values{"env": {"draft"}}, map[string]any{"value_es": "hola", "name": "plan", "data_type": "string"}},
		{"update_bot_attribute", map[string]any{"botId": "b1", "attributeId": "a1", "env": "draft,live", "desc": "new", "localizedValues": map[string]any{"value_es": "adios"}}, http.MethodPatch, "/bots/b1/attributes/a1", url.Values{"env": {"draft,live"}}, map[string]any{"value_es": "adios", "desc": "new"}},
		{"delete_bot_attribute", map[string]any{"botId": "b1", "attributeId": "a1"}, http.MethodDelete, "/bots/b1/attributes/a1", nil, nil},
		{"publish_bot", map[string]any{"botId": "b1"}, http.MethodPost, "/bots/b1/publish", nil, nil},
		{"get_user", map[string]any{"botId": "b1", "userId": "u1"}, http.MethodGet, "/bots/b1/users/u1", nil, nil},
		{"update_user_attributes", map[string]any{"botId": "b1", "userId": "u1", "attributes": map[string]any{"tier": "gold"}}, http.MethodPatch, "/bots/b1/users/u1", nil, map[string]any{"tier": "gold"}},
		{"create_user_attribute", map[string]any{"botId": "b1", "field_name": "plan", "field_type": "string"}, http.MethodPost, "/bots/b1/users/attributes", nil, map[string]any{"field_name": "plan", "field_type": "string"}},
		{"list_cms_entities", map[string]any{"botId": "b1", "env": "live"}, http.MethodGet, "/bots/b1/cms_entities", url.Values{"env": {"live"}}, nil},
		{"create_cms_entity", map[string]any{"botId": "b1", "env": "draft", "name": "Products", "fields": []any{map[string]any{"unique_name": "sku"}}}, http.MethodPost, "/bots/b1/cms_entities", url.Values{"env": {"draft"}}, map[string]any{"name": "Products", "fields": []any{map[string]any{"unique_name": "sku"}}}},
		{"get_cms_entity", map[string]any{"botId": "b1", "entityId": "e1", "env": "live"}, http.MethodGet, "/bots/b1/cms_entities/e1", url.Values{"env": {"live"}}, nil},
		{"update_cms_entity", map[string]any{"botId": "b1", "entityId": "e1", "name": "Renamed"}, http.MethodPatch, "/bots/b1/cms_entities/e1", nil, map[string]any{"name": "Renamed"}},
		{"delete_cms_entity", map[string]any{"botId": "b1", "entityId": "e1"}, http.MethodDelete, "/bots/b1/cms_entities/e1", nil, nil},
		{"list_cms_entity_items", map[string]any{"botId": "b1", "entityId": "e1", "env": "live", "page": float64(2), "limit": float64(5), "name": "foo", "status": "enabled"}, http.MethodGet, "/bots/b1/cms_entities/e1/items", url.Values{"env": {"live"}, "page": {"2"}, "limit": {"5"}, "name": {"foo"}, "status": {"enabled"}}, nil},
		{"create_cms_entity_item", map[string]any{"botId": "b1", "entityId": "e1", "env": "draft", "name": "Item", "status": "enabled", "data": map[string]any{"title": "T"}}, http.MethodPost, "/bots/b1/cms_entities/e1/items", url.Values{"env": {"draft"}}, map[string]any{"title": "T", "name": "Item", "status": "enabled"}},
		{"get_cms_entity_item", map[string]any{"botId": "b1", "entityId": "e1", "entityItemId": "i1", "env": "live"}, http.MethodGet, "/bots/b1/cms_entities/e1/items/i1", url.Values{"env": {"live"}}, nil},
		{"update_cms_entity_item", map[string]any{"botId": "b1", "entityId": "e1", "entityItemId": "i1", "data": map[string]any{"title": "T2"}}, http.MethodPatch, "/bots/b1/cms_entities/e1/items/i1", nil, map[string]any{"title": "T2"}},
		{"delete_cms_entity_item", map[string]any{"botId": "b1", "entityId": "e1", "entityItemId": "i1"}, http.MethodDelete, "/bots/b1/cms_entities/e1/items/i1", nil, nil},
	}

	for _, test := range cases {
		t.Run(test.action, func(t *testing.T) {
			out, err := botStarExecute(t, server.executor, "bot_star."+test.action, test.input)
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if out == nil {
				t.Fatalf("%s returned no payload", test.action)
			}
			if server.method != test.method || server.path != test.path {
				t.Fatalf("%s request = %s %s, want %s %s", test.action, server.method, server.path, test.method, test.path)
			}
			wantQuery := ""
			if test.query != nil {
				wantQuery = test.query.Encode()
			}
			if server.query != wantQuery {
				t.Fatalf("%s query = %q, want %q", test.action, server.query, wantQuery)
			}
			if test.body != nil {
				var body map[string]any
				if err := json.Unmarshal([]byte(server.body), &body); err != nil {
					t.Fatalf("%s body: %v", test.action, err)
				}
				if !reflect.DeepEqual(body, test.body) {
					t.Fatalf("%s body = %#v, want %#v", test.action, body, test.body)
				}
			}
		})
	}
}

func TestBotStarSuccessNormalization(t *testing.T) {
	t.Parallel()
	server := newBotStarTestServer(t)

	server.response = `{"status":"ok"}`
	out, err := botStarExecute(t, server.executor, "bot_star.publish_bot", map[string]any{"botId": "b1"})
	if err != nil {
		t.Fatalf("publish_bot: %v", err)
	}
	if payload := out.(map[string]any); payload["success"] != true || payload["status"] != "ok" {
		t.Fatalf("publish payload = %#v", payload)
	}

	server.response = `{"status":"failed"}`
	out, err = botStarExecute(t, server.executor, "bot_star.delete_cms_entity", map[string]any{"botId": "b1", "entityId": "e1"})
	if err != nil {
		t.Fatalf("delete_cms_entity: %v", err)
	}
	if payload := out.(map[string]any); payload["success"] != false || payload["status"] != "failed" {
		t.Fatalf("delete payload = %#v", payload)
	}
}

func TestBotStarInvalidInput(t *testing.T) {
	t.Parallel()
	server := newBotStarTestServer(t)

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing bot", "bot_star.get_bot", map[string]any{}},
		{"attributes not object", "bot_star.update_user_attributes", map[string]any{"botId": "b1", "userId": "u1", "attributes": "gold"}},
		{"missing entity item", "bot_star.get_cms_entity_item", map[string]any{"botId": "b1", "entityId": "e1"}},
		{"data name conflict", "bot_star.create_cms_entity_item", map[string]any{"botId": "b1", "entityId": "e1", "data": map[string]any{"name": "x"}, "name": "y"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := botStarExecute(t, server.executor, test.action, test.input)
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBotStarErrors(t *testing.T) {
	t.Parallel()
	server := newBotStarTestServer(t)

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := server.executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "bot_star.list_bots", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := server.executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bot_star.unknown", Credentials: botStarTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)

	for _, test := range []struct {
		status int
		code   string
		want   int
	}{
		{http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, "provider_error", http.StatusBadRequest},
		{http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		server.status, server.response = test.status, `{"message":"upstream said no"}`
		_, err := botStarExecute(t, server.executor, "bot_star.list_bots", map[string]any{})
		providertest.RequireRuntimeStatus(t, err, test.code, test.want)
	}
}

func TestBotStarIdentity(t *testing.T) {
	t.Parallel()
	server := newBotStarTestServer(t)
	server.response = `[{"id":"bot1","name":"Support","team_name":"Acme"}]`

	identity, err := server.executor.QueryIdentity(context.Background(), botStarTestCredentials)
	if err != nil || identity != "bot_star:bot1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	if server.path != "/bots/" {
		t.Fatalf("identity path = %s", server.path)
	}

	server.status, server.response = http.StatusForbidden, `{"message":"bad token"}`
	_, err = server.executor.QueryIdentity(context.Background(), botStarTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
