package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ablyControlTestCredentials = `{"apiKey":"control-token"}`

func newAblyControlTestExecutor(t *testing.T, handler http.HandlerFunc) *ablyControlExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAblyControlExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAblyControlGetCurrentAccount(t *testing.T) {
	t.Parallel()

	var authorization string
	executor := newAblyControlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		if r.Method != http.MethodGet || r.URL.Path != "/me" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{
			"token": {"id": 7, "name": "cli", "capabilities": ["read:apps", 5]},
			"user": {"id": 3, "email": "dev@example.com"},
			"account": {"id": "acc_1", "name": "Acme"}
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.get_current_account",
		Credentials: ablyControlTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_current_account: %v", err)
	}
	if authorization != "Bearer control-token" {
		t.Fatalf("authorization = %q", authorization)
	}
	me := out.(map[string]any)["me"].(map[string]any)
	token := me["token"].(map[string]any)
	if token["id"] != float64(7) || token["name"] != "cli" || len(token["capabilities"].([]any)) != 1 {
		t.Fatalf("token = %#v", token)
	}
	if me["user"].(map[string]any)["email"] != "dev@example.com" {
		t.Fatalf("user = %#v", me["user"])
	}
	account := me["account"].(map[string]any)
	if account["id"] != "acc_1" || account["name"] != "Acme" {
		t.Fatalf("account = %#v", account)
	}
}

func TestAblyControlAppsAndQueues(t *testing.T) {
	t.Parallel()

	var createBody, queueBody map[string]any
	executor := newAblyControlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acc_1/apps":
			_, _ = io.WriteString(w, `[{"id":"app_1","name":"One","tlsOnly":true,"accountId":"acc_1"}]`)
		case r.Method == http.MethodPost && r.URL.Path == "/accounts/acc_1/apps":
			_ = json.NewDecoder(r.Body).Decode(&createBody)
			_, _ = io.WriteString(w, `{"id":"app_2","name":"Two"}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/apps/app_2":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/apps/app_2/queues":
			_ = json.NewDecoder(r.Body).Decode(&queueBody)
			_, _ = io.WriteString(w, `{"id":"queue_1","name":"q","region":"eu-west-1-a","ttl":60}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.list_apps",
		Input:       map[string]any{"accountId": "acc_1"},
		Credentials: ablyControlTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_apps: %v", err)
	}
	apps := out.(map[string]any)["apps"].([]any)
	app := apps[0].(map[string]any)
	if app["id"] != "app_1" || app["tlsOnly"] != true || app["status"] != nil {
		t.Fatalf("app = %#v", app)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.create_app",
		Input:       map[string]any{"accountId": "acc_1", "name": "Two", "tlsOnly": false, "apnsCertificate": nil},
		Credentials: ablyControlTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_app: %v", err)
	}
	if createBody["name"] != "Two" || createBody["tlsOnly"] != false {
		t.Fatalf("create body = %#v", createBody)
	}
	if value, ok := createBody["apnsCertificate"]; !ok || value != nil {
		t.Fatalf("create body apnsCertificate = %#v", createBody)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.delete_app",
		Input:       map[string]any{"appId": "app_2"},
		Credentials: ablyControlTestCredentials,
	})
	if err != nil {
		t.Fatalf("delete_app: %v", err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.create_queue",
		Input:       map[string]any{"appId": "app_2", "name": "q", "region": "eu-west-1-a", "ttl": float64(60)},
		Credentials: ablyControlTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_queue: %v", err)
	}
	if queueBody["ttl"] != float64(60) || queueBody["name"] != "q" {
		t.Fatalf("queue body = %#v", queueBody)
	}
	queue := out.(map[string]any)["queue"].(map[string]any)
	if queue["id"] != "queue_1" || queue["ttl"] != float64(60) || queue["deadletter"] != nil {
		t.Fatalf("queue = %#v", queue)
	}
}

func TestAblyControlErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusNotFound
	executor := newAblyControlTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"message":"nope"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.list_keys",
		Input:       map[string]any{"appId": "app_1"},
		Credentials: ablyControlTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.list_keys",
		Input:       map[string]any{"appId": "app_1"},
		Credentials: ablyControlTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusUnauthorized
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.list_keys",
		Input:       map[string]any{"appId": "app_1"},
		Credentials: ablyControlTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAblyControlInvalidInputAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newAblyControlTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.list_apps",
		Credentials: ablyControlTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.create_key",
		Input:       map[string]any{"appId": "app_1", "name": "key"},
		Credentials: ablyControlTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ably_control.get_current_account",
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably_control.unknown",
		Credentials: ablyControlTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
