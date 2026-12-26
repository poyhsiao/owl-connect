package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const webinarjamTestCredentials = `{"apiKey":"webinarjam-secret"}`

func newWebinarjamTestExecutor(t *testing.T, handler http.HandlerFunc) *webinarjamExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWebinarjamExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWebinarjamActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotForm string
	executor := newWebinarjamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = r.ParseForm()
		gotForm = r.Form.Encode()
		switch gotPath {
		case "/webinars":
			_, _ = w.Write([]byte(`{"status":"success","webinars":[{"webinar_id":1}]}`))
		case "/webinar":
			_, _ = w.Write([]byte(`{"status":"success","webinar":{"webinar_id":1,"name":"Demo"}}`))
		case "/registrants":
			_, _ = w.Write([]byte(`{"status":"success","registrants":[{"email":"a@example.com"}]}`))
		case "/register":
			_, _ = w.Write([]byte(`{"status":"success","user":{"email":"a@example.com"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webinarjam.list_webinars", Credentials: webinarjamTestCredentials,
	})
	if err != nil || gotPath != "/webinars" || !strings.Contains(gotForm, "api_key=webinarjam-secret") {
		t.Fatalf("list_webinars: out=%#v err=%v path=%s form=%s", out, err, gotPath, gotForm)
	}
	if len(out.(map[string]any)["webinars"].([]any)) != 1 {
		t.Fatalf("webinars=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webinarjam.get_webinar", Input: map[string]any{"webinarId": 1}, Credentials: webinarjamTestCredentials,
	})
	if err != nil || gotPath != "/webinar" || !strings.Contains(gotForm, "webinar_id=1") ||
		out.(map[string]any)["webinar"].(map[string]any)["name"] != "Demo" {
		t.Fatalf("get_webinar: out=%#v err=%v form=%s", out, err, gotForm)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webinarjam.list_registrants", Input: map[string]any{"webinarId": 1, "attendedLive": true, "page": 2},
		Credentials: webinarjamTestCredentials,
	})
	if err != nil || gotPath != "/registrants" || !strings.Contains(gotForm, "attended_live=true") ||
		len(out.(map[string]any)["registrants"].([]any)) != 1 {
		t.Fatalf("list_registrants: out=%#v err=%v form=%s", out, err, gotForm)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webinarjam.register_user",
		Input: map[string]any{
			"webinarId": 1, "firstName": "Ada", "email": "a@example.com", "schedule": 3,
			"customFields": map[string]any{"company": "Owl", "tags": []any{"vip"}},
		},
		Credentials: webinarjamTestCredentials,
	})
	if err != nil || gotPath != "/register" || !strings.Contains(gotForm, "first_name=Ada") ||
		!strings.Contains(gotForm, "company=Owl") || !strings.Contains(gotForm, "tags=") ||
		out.(map[string]any)["registration"].(map[string]any)["email"] != "a@example.com" {
		t.Fatalf("register_user: out=%#v err=%v form=%s", out, err, gotForm)
	}
}

func TestWebinarjamValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWebinarjamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":"error","message":"invalid api_key webinarjam-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webinarjam.list_registrants", Input: map[string]any{}, Credentials: webinarjamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webinarjam.register_user", Input: map[string]any{"webinarId": 1},
		Credentials: webinarjamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webinarjam.list_webinars", Credentials: webinarjamTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "webinarjam-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "webinarjam.list_webinars", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webinarjam.unknown", Credentials: webinarjamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
