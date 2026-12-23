package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const callpageTestCredentials = `{"apiKey":"test-token"}`

func newCallpageTestExecutor(t *testing.T, handler http.HandlerFunc) *callpageExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCallpageExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCallpageListCalls(t *testing.T) {
	t.Parallel()

	var gotAuth string
	var gotQuery url.Values
	executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotQuery = r.Header.Get("Authorization"), r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[{"id":1}],"meta":{"count":1}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callpage.list_calls",
		Input: map[string]any{
			"display_hidden": true, "call_ids": []any{float64(1), float64(2)}, "phone_number": " +1555 ",
			"statuses": []any{"answered"}, "date_from": float64(100), "limit": float64(10), "offset": float64(5),
		},
		Credentials: callpageTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_calls: %v", err)
	}
	if gotAuth != "test-token" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if gotQuery.Get("display_hidden") != "1" || gotQuery.Get("phone_number") != "+1555" || gotQuery.Get("date_from") != "100" {
		t.Fatalf("query = %#v", gotQuery)
	}
	if got := gotQuery["call_id[]"]; len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Fatalf("call_id[] = %#v", got)
	}
	if got := gotQuery["statuses[]"]; len(got) != 1 || got[0] != "answered" {
		t.Fatalf("statuses[] = %#v", got)
	}
	payload := out.(map[string]any)
	if len(payload["calls"].([]any)) != 1 || payload["pagination"].(map[string]any)["count"] != float64(1) {
		t.Fatalf("out = %#v", payload)
	}
}

func TestCallpageGetCall(t *testing.T) {
	t.Parallel()

	var gotPath string
	executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.WriteString(w, `{"data":{"id":7}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callpage.get_call", Input: map[string]any{"call_id": float64(7)}, Credentials: callpageTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_call: %v", err)
	}
	if gotPath != "/api/v3/external/calls/7" {
		t.Fatalf("path = %q", gotPath)
	}
	if out.(map[string]any)["call"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("out = %#v", out)
	}
}

func TestCallpageListUsers(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[{"id":1}],"meta":{"count":1}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callpage.list_users", Input: map[string]any{"offset": float64(2), "limit": float64(5)},
		Credentials: callpageTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_users: %v", err)
	}
	if gotQuery.Get("offset") != "2" || gotQuery.Get("limit") != "5" {
		t.Fatalf("query = %#v", gotQuery)
	}
	payload := out.(map[string]any)
	if len(payload["users"].([]any)) != 1 || payload["pagination"].(map[string]any)["count"] != float64(1) {
		t.Fatalf("out = %#v", payload)
	}
}

func TestCallpageGetUser(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":{"id":3}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callpage.get_user", Input: map[string]any{"email": " a@example.com "}, Credentials: callpageTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_user: %v", err)
	}
	if gotQuery.Get("email") != "a@example.com" {
		t.Fatalf("query = %#v", gotQuery)
	}
	if out.(map[string]any)["user"].(map[string]any)["id"] != float64(3) {
		t.Fatalf("out = %#v", out)
	}
}

func TestCallpageListWidgets(t *testing.T) {
	t.Parallel()

	executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/external/widgets/all" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":[{"id":1},{"id":2}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callpage.list_widgets", Credentials: callpageTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_widgets: %v", err)
	}
	payload := out.(map[string]any)
	if len(payload["widgets"].([]any)) != 2 || payload["pagination"] != nil {
		t.Fatalf("out = %#v", payload)
	}
}

func TestCallpageGetWidget(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":{"id":4}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callpage.get_widget", Input: map[string]any{"widget_id": float64(4)}, Credentials: callpageTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_widget: %v", err)
	}
	if gotQuery.Get("widget_id") != "4" {
		t.Fatalf("query = %#v", gotQuery)
	}
	if out.(map[string]any)["widget"].(map[string]any)["id"] != float64(4) {
		t.Fatalf("out = %#v", out)
	}
}

func TestCallpageCreateWidgetCall(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotBody map[string]any
	executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"data":{"id":99}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "callpage.create_widget_call",
		Input:       map[string]any{"widget_id": float64(4), "tel": " +1555 ", "department_id": float64(2)},
		Credentials: callpageTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_widget_call: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v1/external/widgets/call" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotBody["id"] != float64(4) || gotBody["tel"] != "+1555" || gotBody["department_id"] != float64(2) {
		t.Fatalf("body = %#v", gotBody)
	}
	if out.(map[string]any)["call_request_id"] != 99 {
		t.Fatalf("out = %#v", out)
	}
}

func TestCallpageInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing call id", "callpage.get_call", map[string]any{}},
		{"zero call id", "callpage.get_call", map[string]any{"call_id": float64(0)}},
		{"user without lookup", "callpage.get_user", map[string]any{}},
		{"user with both lookups", "callpage.get_user", map[string]any{"id": float64(1), "email": "a@example.com"}},
		{"widget call department and manager", "callpage.create_widget_call", map[string]any{
			"widget_id": float64(1), "tel": "1", "department_id": float64(1), "manager_id": float64(1),
		}},
		{"widget call missing tel", "callpage.create_widget_call", map[string]any{"widget_id": float64(1)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: callpageTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestCallpageUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "provider_error", http.StatusBadRequest},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "provider_error", http.StatusBadRequest},
		{"unprocessable", http.StatusUnprocessableEntity, `{"message":"bad"}`, "provider_error", http.StatusBadRequest},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"payload error", http.StatusOK, `{"hasError":true,"errorCode":400,"message":"bad"}`, "provider_error", http.StatusBadGateway},
		{"payload unauthorized", http.StatusOK, `{"hasError":true,"errorCode":401}`, "provider_error", http.StatusBadGateway},
		{"invalid envelope", http.StatusOK, `"text"`, "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{"missing data", http.StatusOK, `{}`, "provider_error", http.StatusBadGateway},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "callpage.get_call", Input: map[string]any{"call_id": float64(1)}, Credentials: callpageTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestCallpageCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCallpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "callpage.get_call", Input: map[string]any{"call_id": float64(1)}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCallpageUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewCallpageExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "callpage.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
