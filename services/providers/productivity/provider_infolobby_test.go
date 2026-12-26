package productivity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const infoLobbyCredentials = `{"apiKey":"infolobby-secret"}`

func newInfoLobbyTestExecutor(t *testing.T, handler http.HandlerFunc) *infolobbyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewInfoLobbyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestInfoLobbyActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotMethod, gotPath string
	var gotBody map[string]any
	executor := newInfoLobbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotMethod, gotPath = r.Header.Get("authorization"), r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		gotBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		}
		switch gotPath {
		case "/spaces/list":
			_, _ = io.WriteString(w, `[{"id":1,"account":"Acme"}]`)
		case "/space/1/get":
			_, _ = io.WriteString(w, `{"id":1}`)
		case "/space/1/tables/list":
			_, _ = io.WriteString(w, `[{"id":2}]`)
		case "/table/2/get":
			_, _ = io.WriteString(w, `{"id":2}`)
		case "/table/2/records/create", "/table/2/record/3/get", "/table/2/record/3/update":
			_, _ = io.WriteString(w, `{"id":3}`)
		case "/table/2/record/3/delete":
			_, _ = io.WriteString(w, `{"deleted":true}`)
		case "/table/2/records/query":
			_, _ = io.WriteString(w, `[{"id":3}]`)
		case "/table/2/records/count":
			_, _ = io.WriteString(w, `{"count":1,"total":4,"total_approx":false,"restricted":false}`)
		default:
			t.Errorf("unexpected %s %s", gotMethod, gotPath)
		}
	})

	spaces, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "infolobby.list_spaces", Input: map[string]any{}, Credentials: infoLobbyCredentials,
	})
	if err != nil || gotAuth != "Bearer infolobby-secret" || len(spaces.(map[string]any)["spaces"].([]any)) != 1 {
		t.Fatalf("list_spaces = %#v, auth=%q, %v", spaces, gotAuth, err)
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"infolobby.get_space", map[string]any{"spaceId": float64(1)}, "space"},
		{"infolobby.list_tables", map[string]any{"spaceId": float64(1)}, "tables"},
		{"infolobby.get_table", map[string]any{"tableId": float64(2)}, "table"},
		{"infolobby.create_record", map[string]any{"tableId": float64(2), "data": map[string]any{"title": "Hi"}}, "record"},
		{"infolobby.get_record", map[string]any{"tableId": float64(2), "recordId": float64(3)}, "record"},
		{"infolobby.update_record", map[string]any{"tableId": float64(2), "recordId": float64(3), "data": map[string]any{"title": "Bye"}}, "record"},
		{"infolobby.delete_record", map[string]any{"tableId": float64(2), "recordId": float64(3)}, "result"},
		{"infolobby.query_records", map[string]any{"tableId": float64(2), "search": "Hi", "limit": float64(10)}, "records"},
		{"infolobby.count_records", map[string]any{"tableId": float64(2)}, "count"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: infoLobbyCredentials,
		})
		if err != nil || out.(map[string]any)[test.key] == nil {
			t.Fatalf("%s = %#v, %v", test.action, out, err)
		}
	}
	if gotMethod != http.MethodPost || gotPath != "/table/2/records/count" {
		t.Fatalf("count_records request = %s %s %#v", gotMethod, gotPath, gotBody)
	}
}

func TestInfoLobbyInputValidation(t *testing.T) {
	t.Parallel()
	executor := newInfoLobbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing spaceId", "infolobby.get_space", map[string]any{}},
		{"missing tableId", "infolobby.get_table", map[string]any{}},
		{"missing data", "infolobby.create_record", map[string]any{"tableId": float64(2)}},
		{"missing recordId", "infolobby.get_record", map[string]any{"tableId": float64(2)}},
		{"bad filter", "infolobby.query_records", map[string]any{"tableId": float64(2), "filters": []any{map[string]any{"value": "x"}}}},
		{"bad orderDir", "infolobby.query_records", map[string]any{"tableId": float64(2), "orderDir": "UP"}},
		{"limit too high", "infolobby.query_records", map[string]any{"tableId": float64(2), "limit": float64(1001)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: infoLobbyCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestInfoLobbyCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := newInfoLobbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "infolobby.list_spaces", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `slow infolobby-secret`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `bad infolobby-secret`, "provider_error", 502},
		{"documented client error", http.StatusInternalServerError, `Invalid Table`, "invalid_input", http.StatusUnprocessableEntity},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newInfoLobbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "infolobby.list_spaces", Input: map[string]any{}, Credentials: infoLobbyCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "infolobby-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestInfoLobbyUnknownAction(t *testing.T) {
	t.Parallel()
	_, err := NewInfoLobbyExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "infolobby.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
