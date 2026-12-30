package devtools

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKomariExecutor(t *testing.T) {
	t.Parallel()

	type rpcRequest struct {
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	var last rpcRequest
	var lastAuth string
	var serverURL string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		last = rpcRequest{}
		_ = json.Unmarshal(raw, &last)
		w.Header().Set("content-type", "application/json")
		var result any
		switch last.Method {
		case "public:getMe":
			result = map[string]any{"uuid": "u1", "username": "admin"}
		case "public:getNodesInformation":
			result = []any{map[string]any{"uuid": "n1", "name": "node1", "ipv4": "10.0.0.1", "token": "node-token"}}
		case "admin:getClient":
			result = map[string]any{"uuid": "n1", "name": "node1", "ipv4": "10.0.0.2"}
		case "admin:listClients":
			result = []any{map[string]any{"uuid": "n1", "name": "node1", "ipv4": "10.0.0.2"}}
		case "admin:getSessions":
			digest := sha256.Sum256([]byte("session-token-1"))
			result = map[string]any{
				"current": "session-token-1",
				"data":    []any{map[string]any{"session": "session-token-1", "uuid": "u1"}},
			}
			_ = hex.EncodeToString(digest[:])
		case "public:getVersion":
			result = map[string]any{"version": "1.3.2", "hash": "abc"}
		case "admin:deleteSession":
			result = map[string]any{"success": true}
		case "public:getClientRecentRecords":
			result = []any{map[string]any{"cpu": 10}}
		default:
			result = map[string]any{"ok": true}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
	})
	serverURL = server.URL
	executor := NewKomariExecutor()
	executor.client = server.Client()
	credentials := `{"apiKey":"km-secret","baseUrl":"` + serverURL + `/api/rpc2"}`

	for _, tc := range []struct {
		action, method, key string
		input               map[string]any
	}{
		{"komari.get_current_user", "public:getMe", "", nil},
		{"komari.list_nodes", "public:getNodesInformation", "nodes", nil},
		{"komari.get_client", "admin:getClient", "client", map[string]any{"uuid": "n1"}},
		{"komari.list_clients", "admin:listClients", "clients", nil},
		{"komari.get_recent_metrics", "public:getClientRecentRecords", "records", map[string]any{"uuid": "n1"}},
		{"komari.get_version", "public:getVersion", "", nil},
		{"komari.clear_records", "admin:clearRecords", "", map[string]any{"uuid": "n1"}},
		{"komari.edit_offline_notifications", "admin:editOfflineNotification", "", map[string]any{"notifications": []any{map[string]any{"id": 1}}}},
		{"komari.enable_offline_notifications", "admin:enableOfflineNotification", "", map[string]any{"clients": []any{"n1"}}},
		{"komari.list_load_notifications", "admin:getAllLoadNotifications", "notifications", nil},
		{"komari.get_load_history", "public:getRecordsByUUID", "", map[string]any{"uuid": "n1", "hours": float64(12)}},
	} {
		last = rpcRequest{}
		out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.Method != tc.method || lastAuth != "Bearer km-secret" {
			t.Fatalf("%s rpc = %#v, auth = %q", tc.action, last.Method, lastAuth)
		}
		payload, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
		if tc.key != "" && payload[tc.key] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}
	if list, ok := last.Params["hours"].(string); !ok || list != "12" {
		t.Fatalf("stringifyFields params = %#v", last.Params)
	}

	sessionsOut, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "komari.list_sessions", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_sessions: %v", err)
	}
	digest := sha256.Sum256([]byte("session-token-1"))
	wantID := hex.EncodeToString(digest[:])
	sessions := sessionsOut.(map[string]any)["sessions"].([]any)
	if len(sessions) != 1 || sessions[0].(map[string]any)["session_id"] != wantID || sessions[0].(map[string]any)["session_token"] != nil {
		t.Fatalf("sessions = %#v", sessions)
	}

	for _, action := range []string{"komari.get_client", "komari.get_clipboard", "komari.get_recent_metrics"} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
			ActionID: action, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "komari.get_version"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "komari.get_version", Credentials: `{"apiKey":"km-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "komari.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	rpcErrorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32040,"message":"bad km-secret"}}`)
	})
	executor.client = rpcErrorServer.Client()
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "komari.get_version", Credentials: `{"apiKey":"km-secret","baseUrl":"` + rpcErrorServer.URL + `/api/rpc2"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "km-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
