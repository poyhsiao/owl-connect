package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const membervaultTestCredentials = `{"apiKey":"mv-secret","accountUrl":"demo"}`

func TestMembervaultExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	status := http.StatusOK
	body := `{"courses":[{"course_id":7,"course_name":"Intro"}]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMembervaultExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = server.Client(), server.URL, true
	execute := func(action string, credentials string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	out, err := execute("membervault.list_courses", membervaultTestCredentials, nil)
	if err != nil {
		t.Fatalf("list_courses: %v", err)
	}
	if lastRequest.URL.Path != "/get_courses" || lastRequest.URL.Query().Get("apikey") != "mv-secret" {
		t.Fatalf("list_courses = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	result, _ := out.(map[string]any)
	courses, _ := result["courses"].([]any)
	if len(courses) != 1 || courses[0].(map[string]any)["courseName"] != "Intro" {
		t.Fatalf("list_courses = %#v", result)
	}

	status, body = http.StatusOK, `{"user_id":42,"message":"added"}`
	out, err = execute("membervault.add_user", membervaultTestCredentials, map[string]any{
		"email": "a@example.com", "courseId": 7, "firstName": "Ada",
	})
	if err != nil {
		t.Fatalf("add_user: %v", err)
	}
	if lastRequest.URL.Path != "/add_user" || lastRequest.URL.Query().Get("course_id") != "7" {
		t.Fatalf("add_user = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	result, _ = out.(map[string]any)
	if result["userId"] != float64(42) || result["message"] != "added" {
		t.Fatalf("add_user = %#v", result)
	}

	status, body = http.StatusOK, `{"message":"removed"}`
	if _, err := execute("membervault.remove_user", membervaultTestCredentials, map[string]any{"email": "a@example.com", "courseId": 7}); err != nil {
		t.Fatalf("remove_user: %v", err)
	}
	if lastRequest.URL.Path != "/remove_user" || lastRequest.URL.Query().Get("course_id") != "7" {
		t.Fatalf("remove_user = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}

	status, body = http.StatusOK, `{"message":"deleted"}`
	if _, err := execute("membervault.delete_user", membervaultTestCredentials, map[string]any{"email": "a@example.com"}); err != nil {
		t.Fatalf("delete_user: %v", err)
	}
	if lastRequest.URL.Path != "/delete_user" {
		t.Fatalf("delete_user path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusUnauthorized, `{"message":"invalid apikey mv-secret"}`
	_, err = execute("membervault.list_courses", membervaultTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mv-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusOK, `{"success":false,"error":"bad apikey mv-secret"}`
	_, err = execute("membervault.list_courses", membervaultTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mv-secret") {
		t.Fatalf("secret leaked in payload error: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow"}`
	_, err = execute("membervault.list_courses", membervaultTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("membervault.list_courses", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("membervault.list_courses", `{"apiKey":"k","accountUrl":"https://evil.example.com/api"}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("membervault.add_user", membervaultTestCredentials, map[string]any{"email": "a@example.com"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
