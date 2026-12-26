package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const boldsignTestCredentials = `{"apiKey":"bold-key","region":"eu"}`

func boldsignTestExecutor(server *httptest.Server) *boldsignExecutor {
	return &boldsignExecutor{client: server.Client(), baseURL: server.URL}
}

func boldsignExecute(executor *boldsignExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBoldSignActions(t *testing.T) {
	t.Parallel()
	var method, path, apiKey string
	var query url.Values
	var body map[string]any
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, apiKey, query = r.Method, r.URL.Path, r.Header.Get("X-API-KEY"), r.URL.Query()
		body = nil
		if raw, err := io.ReadAll(r.Body); err == nil && len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		_, _ = io.WriteString(w, response)
	})
	executor := boldsignTestExecutor(server)

	response = `{"BalanceCredits":42.5}`
	out, err := boldsignExecute(executor, "boldsign.get_api_credits", map[string]any{}, boldsignTestCredentials)
	if err != nil {
		t.Fatalf("get api credits: %v", err)
	}
	if method != http.MethodGet || path != "/v1/plan/apiCreditsCount" || apiKey != "bold-key" {
		t.Fatalf("request = %s %s key=%s", method, path, apiKey)
	}
	if out.(map[string]any)["balanceCredits"] != 42.5 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"result":[{"documentId":"doc-1","messageTitle":"Title","status":"Completed","createdDate":10,"labels":["a","b"],"cursor":2}],"pageDetails":{"page":1,"pageSize":10,"totalRecordsCount":1,"totalPages":1}}`
	out, err = boldsignExecute(executor, "boldsign.list_documents", map[string]any{
		"statuses": []any{"Completed"}, "sentBy": []any{"a@example.com"}, "nextCursor": float64(2),
	}, boldsignTestCredentials)
	if err != nil {
		t.Fatalf("list documents: %v", err)
	}
	if path != "/v1/document/list" || query.Get("Page") != "1" || query.Get("Status") != "Completed" ||
		query.Get("SentBy") != "a@example.com" || query.Get("NextCursor") != "2" {
		t.Fatalf("query = %v", query)
	}
	documents := out.(map[string]any)["documents"].([]any)
	document := documents[0].(map[string]any)
	if document["documentId"] != "doc-1" || document["title"] != "Title" || document["createdAt"] != float64(10) {
		t.Fatalf("document = %#v", document)
	}
	if pagination := out.(map[string]any)["pagination"].(map[string]any); pagination["totalRecords"] != float64(1) {
		t.Fatalf("pagination = %#v", pagination)
	}

	response = `{"templateId":"tpl-1","title":"T","roles":[{"roleIndex":1}],"files":[{"fileId":"f"}],"templateLabels":["x"]}`
	out, err = boldsignExecute(executor, "boldsign.get_template_details", map[string]any{"templateId": "tpl-1"}, boldsignTestCredentials)
	if err != nil {
		t.Fatalf("get template details: %v", err)
	}
	if path != "/v1/template/properties" || query.Get("templateId") != "tpl-1" {
		t.Fatalf("request = %s query=%v", path, query)
	}
	template := out.(map[string]any)["template"].(map[string]any)
	if len(template["roles"].([]map[string]any)) != 1 || len(template["files"].([]map[string]any)) != 1 {
		t.Fatalf("template = %#v", template)
	}

	response = `{"documentId":"doc-9"}`
	out, err = boldsignExecute(executor, "boldsign.send_document_from_template", map[string]any{
		"templateId": "tpl-1",
		"title":      "Please sign",
		"roles":      []any{map[string]any{"roleIndex": float64(1), "signerName": "Alice", "signerEmail": "alice@example.com"}},
		"cc":         []any{"cc@example.com"},
		"disableSms": true,
		"metadata":   map[string]any{"order": "42"},
	}, boldsignTestCredentials)
	if err != nil {
		t.Fatalf("send from template: %v", err)
	}
	if method != http.MethodPost || path != "/v1/template/send" || query.Get("templateId") != "tpl-1" {
		t.Fatalf("request = %s %s query=%v", method, path, query)
	}
	if body["title"] != "Please sign" || body["disableSMS"] != true {
		t.Fatalf("body = %#v", body)
	}
	if roles := body["roles"].([]any); roles[0].(map[string]any)["signerName"] != "Alice" {
		t.Fatalf("roles = %#v", roles)
	}
	if cc := body["cc"].([]any); cc[0].(map[string]any)["emailAddress"] != "cc@example.com" {
		t.Fatalf("cc = %#v", cc)
	}
	if meta := body["metaData"].(map[string]any); meta["order"] != "42" {
		t.Fatalf("metaData = %#v", meta)
	}
	if out.(map[string]any)["documentId"] != "doc-9" {
		t.Fatalf("out = %#v", out)
	}
}

func TestBoldSignInvalidInput(t *testing.T) {
	t.Parallel()
	executor := boldsignTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"boldsign.get_document_details", map[string]any{}},
		{"boldsign.get_template_details", map[string]any{}},
		{"boldsign.send_document_from_template", map[string]any{"roles": []any{}}},
		{"boldsign.send_document_from_template", map[string]any{"templateId": "tpl-1", "fileUrls": "bad"}},
		{"boldsign.list_documents", map[string]any{"statuses": "bad"}},
	} {
		_, err := boldsignExecute(executor, test.action, test.input, boldsignTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := boldsignExecute(executor, "boldsign.unknown", map[string]any{}, boldsignTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBoldSignUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"error":"nope"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := boldsignTestExecutor(server)
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := boldsignExecute(executor, "boldsign.get_api_credits", map[string]any{}, boldsignTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	response = `{"pageDetails":{}}`
	_, err := boldsignExecute(executor, "boldsign.list_documents", map[string]any{}, boldsignTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	response = `{"BalanceCredits":"bad"}`
	_, err = boldsignExecute(executor, "boldsign.get_api_credits", map[string]any{}, boldsignTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBoldSignFileURLsRejectPrivateTargets(t *testing.T) {
	t.Parallel()
	executor := boldsignTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call %s", r.URL.Path)
	}))
	for _, fileURL := range []string{
		"http://127.0.0.1/secret.pdf",
		"https://127.0.0.1/secret.pdf",
		"https://10.0.0.1/secret.pdf",
		"http://example.com/secret.pdf",
		"file:///etc/passwd",
		"not-a-url",
	} {
		_, err := boldsignExecute(executor, "boldsign.send_document_from_template", map[string]any{
			"templateId": "tpl-1",
			"title":      "Agreement",
			"fileUrls":   []any{fileURL},
		}, boldsignTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestBoldSignCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := boldsignTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{
		"", "not-json", `{}`, `{"apiKey":" "}`, `{"apiKey":"key"}`, `{"apiKey":"key","region":"xx"}`,
	} {
		_, err := boldsignExecute(executor, "boldsign.get_api_credits", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBoldSignIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"BalanceCredits":5}`)
	})
	identity, err := boldsignTestExecutor(server).QueryIdentity(context.Background(), boldsignTestCredentials)
	if err != nil || identity != "boldsign:eu" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}
}
