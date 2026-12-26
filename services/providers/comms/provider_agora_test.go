package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestAgoraActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastMethod, lastPath, lastQuery, lastBody string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if user, pass, ok := r.BasicAuth(); !ok || user != "customer" || pass != "secret" {
			t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			return
		}
		switch {
		case r.URL.Path == "/dev/v1/projects":
			_, _ = io.WriteString(w, `{"projects":[{"id":"p1","name":"Proj","vendor_key":"app1","recording_server":"1.2.3.4","status":1,"created":1700000000},{"id":"p2"}]}`)
		case r.URL.Path == "/dev/v1/project" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"projects":[{"id":"p1","name":"Proj"}]}`)
		case r.URL.Path == "/dev/v1/project":
			_, _ = io.WriteString(w, `{"project":{"id":"p3","name":"New"}}`)
		case r.URL.Path == "/dev/v1/project_status":
			_, _ = io.WriteString(w, `{"project":{"id":"p1","status":0}}`)
		case r.URL.Path == "/dev/v1/signkey":
			_, _ = io.WriteString(w, `{"project":{"id":"p1","sign_key":"cert"}}`)
		case r.URL.Path == "/dev/v1/reset_signkey":
			_, _ = io.WriteString(w, `{"project":{"id":"p1","sign_key":"newcert"}}`)
		case r.URL.Path == "/dev/v3/usage":
			_, _ = io.WriteString(w, `{"meta":{"total":2},"usages":[{"date":"2024-01-01","usage":{"duration":10}},{"date":1700000000,"usage":{"minutes":1}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	executor := &agoraExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"secret","customerId":"customer"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agora.list_projects", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("list projects: %v", err)
	}
	projects := out.(map[string]any)["projects"].([]any)
	first := projects[0].(map[string]any)
	if first["id"] != "p1" || first["name"] != "Proj" || first["appId"] != "app1" || first["recordingServer"] != "1.2.3.4" ||
		first["status"] != int64(1) || first["created"] != int64(1700000000) {
		t.Fatalf("project = %#v", first)
	}
	second := projects[1].(map[string]any)
	if second["id"] != "p2" || second["name"] != nil || second["appId"] != nil || second["status"] != nil || second["created"] != nil {
		t.Fatalf("empty project = %#v", second)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "agora.get_project",
		Input:       map[string]any{"projectId": " p1 ", "name": "Proj"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get project: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/dev/v1/project" || lastQuery != "id=p1&name=Proj" {
		t.Fatalf("get request = %s %s?%s", lastMethod, lastPath, lastQuery)
	}
	if out.(map[string]any)["project"].(map[string]any)["id"] != "p1" {
		t.Fatalf("get project = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "agora.create_project",
		Input:       map[string]any{"name": "New", "enableCertificate": true},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil {
		t.Fatalf("create body: %v", err)
	}
	if lastMethod != http.MethodPost || body["name"] != "New" || body["enable_sign_key"] != true {
		t.Fatalf("create request = %s %#v", lastMethod, body)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "agora.update_project_status",
		Input:       map[string]any{"projectId": "p1", "status": float64(0)},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("update status: %v", err)
	}
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil {
		t.Fatalf("status body: %v", err)
	}
	if body["id"] != "p1" || body["status"] != float64(0) {
		t.Fatalf("status body = %#v", body)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "agora.set_primary_certificate",
		Input:       map[string]any{"projectId": "p1", "enable": true},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("set certificate: %v", err)
	}
	if out.(map[string]any)["certificate"] != "cert" {
		t.Fatalf("set certificate = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "agora.reset_primary_certificate",
		Input:       map[string]any{"projectId": "p1"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("reset certificate: %v", err)
	}
	if out.(map[string]any)["certificate"] != "newcert" {
		t.Fatalf("reset certificate = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "agora.get_project_usage",
		Input: map[string]any{
			"projectId": "p1", "fromDate": "2024-01-01", "toDate": "2024-01-31", "business": "default",
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get usage: %v", err)
	}
	if lastQuery != "business=default&from_date=2024-01-01&project_id=p1&to_date=2024-01-31" {
		t.Fatalf("usage query = %q", lastQuery)
	}
	usage := out.(map[string]any)
	if usage["meta"].(map[string]any)["total"] != float64(2) {
		t.Fatalf("usage meta = %#v", usage["meta"])
	}
	records := usage["usages"].([]any)
	if records[0].(map[string]any)["date"] != "2024-01-01" || records[1].(map[string]any)["date"] != int64(1700000000) {
		t.Fatalf("usage records = %#v", records)
	}
}

func TestAgoraErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	body := `{"projects":[]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			return
		}
		_, _ = io.WriteString(w, body)
	})
	executor := &agoraExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"secret","customerId":"customer"}`
	ctx := context.Background()

	for _, input := range []map[string]any{
		{},
		{"projectId": "p1"},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agora.get_project", Input: input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agora.update_project_status", Input: map[string]any{"projectId": "p1"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agora.set_primary_certificate", Input: map[string]any{"projectId": "p1"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, credential := range []string{"", "not-json", `{"apiKey":"secret"}`, `{"customerId":"customer"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agora.list_projects", Input: map[string]any{}, Credentials: credential})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agora.unknown", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusInternalServerError, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
	} {
		status = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agora.list_projects", Input: map[string]any{}, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	body = `not json`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agora.list_projects", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	body = `{"projects":"nope"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agora.list_projects", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestAgoraIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastPath string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_, _ = io.WriteString(w, `{"projects":[{"id":"p1"}]}`)
	})
	executor := &agoraExecutor{client: server.Client(), apiURL: server.URL}

	identity, err := executor.QueryIdentity(context.Background(), `{"apiKey":"secret","customerId":"customer"}`)
	if err != nil || identity != "agora:customer" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	if lastPath != "/dev/v1/projects" {
		t.Fatalf("identity path = %q", lastPath)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), `{"apiKey":"secret","customerId":"customer"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
