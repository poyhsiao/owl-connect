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

const boloformsTestCredentials = `{"apiKey":"bolo-key"}`

func boloformsTestExecutor(server *httptest.Server) *boloformsExecutor {
	return &boloformsExecutor{client: server.Client(), baseURL: server.URL}
}

func boloformsExecute(executor *boloformsExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBoloFormsActions(t *testing.T) {
	t.Parallel()
	var method, path, apiKey, workspace string
	var query url.Values
	var body map[string]any
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, apiKey = r.Method, r.URL.Path, r.Header.Get("x-api-key")
		workspace, query = r.Header.Get("workspaceid"), r.URL.Query()
		body = nil
		if raw, err := io.ReadAll(r.Body); err == nil && len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		_, _ = io.WriteString(w, response)
	})
	executor := boloformsTestExecutor(server)

	response = `{"data":{"documents":[{"documentId":"d1","documentName":"Doc","signingType":"PDF_TEMPLATE","status":"active","createdAt":"2026-01-01","updatedAt":"2026-01-02"}],"documentsCount":1,"page":1,"limit":10}}`
	out, err := boloformsExecute(executor, "boloforms.list_documents", map[string]any{
		"workspaceId": "ws-1", "query": "doc", "page": float64(1), "limit": float64(10),
	}, boloformsTestCredentials)
	if err != nil {
		t.Fatalf("list documents: %v", err)
	}
	if method != http.MethodGet || path != "/signature/get-documents" || apiKey != "bolo-key" || workspace != "ws-1" {
		t.Fatalf("request = %s %s key=%s workspace=%s", method, path, apiKey, workspace)
	}
	if query.Get("query") != "doc" || query.Get("page") != "1" || query.Get("limit") != "10" {
		t.Fatalf("query = %v", query)
	}
	documents := out.(map[string]any)["documents"].([]any)
	if documents[0].(map[string]any)["documentName"] != "Doc" {
		t.Fatalf("documents = %#v", documents)
	}

	response = `{"data":{"documentId":"d1","message":"sent","signers":[{"name":"A","email":"a@b.c","status":"pending","extra":"x"}]}}`
	out, err = boloformsExecute(executor, "boloforms.send_template_for_signing", map[string]any{
		"documentId":  "tpl-1",
		"signingType": "PDF_TEMPLATE",
		"mailSubject": "Please sign",
		"signers":     []any{map[string]any{"name": "A", "email": "a@b.c", "roleColor": "red"}},
	}, boloformsTestCredentials)
	if err != nil {
		t.Fatalf("send template: %v", err)
	}
	if method != http.MethodPost || path != "/signature/pdf-template-lambda" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["documentId"] != "tpl-1" || body["mailData"].(map[string]any)["subject"] != "Please sign" {
		t.Fatalf("body = %#v", body)
	}
	receivers := body["receiversList"].([]any)
	if receivers[0].(map[string]any)["roleColour"] != "red" {
		t.Fatalf("receivers = %#v", receivers)
	}
	result := out.(map[string]any)
	if result["success"] != true || result["documentId"] != "d1" {
		t.Fatalf("result = %#v", result)
	}
	signer := result["signers"].([]any)[0].(map[string]any)
	if signer["name"] != "A" || signer["raw"] == nil {
		t.Fatalf("signer = %#v", signer)
	}

	out, err = boloformsExecute(executor, "boloforms.send_template_for_signing", map[string]any{
		"documentId":  "tpl-2",
		"signingType": "FORM_TEMPLATE",
		"signers":     []any{map[string]any{"name": "A", "email": "a@b.c"}},
	}, boloformsTestCredentials)
	if err != nil {
		t.Fatalf("send form template: %v", err)
	}
	if path != "/signature/pdf-template-lambda" || body["signingType"] != "FORM_TEMPLATE" {
		t.Fatalf("form request = %s %#v", path, body)
	}

	response = `{"data":{"formId":"f1","page":1,"limit":10,"totalCount":2,"responses":[{"responseId":"r1","answers":{"q":"a"}}]}}`
	out, err = boloformsExecute(executor, "boloforms.get_form_responses", map[string]any{"formId": "f1"}, boloformsTestCredentials)
	if err != nil {
		t.Fatalf("get form responses: %v", err)
	}
	if path != "/signature/get-form-responses" || query.Get("formId") != "f1" {
		t.Fatalf("request = %s query=%v", path, query)
	}
	if out.(map[string]any)["total"] != 2 {
		t.Fatalf("out = %#v", out)
	}
	if answers := out.(map[string]any)["responses"].([]any)[0].(map[string]any)["answers"].(map[string]any); answers["q"] != "a" {
		t.Fatalf("answers = %#v", answers)
	}

	response = `{"data":{"templateId":"t1","respondents":[]}}`
	out, err = boloformsExecute(executor, "boloforms.list_template_respondents", map[string]any{"templateId": "t1"}, boloformsTestCredentials)
	if err != nil {
		t.Fatalf("list template respondents: %v", err)
	}
	if path != "/signature/get-template-respondent" || len(out.(map[string]any)["respondents"].([]any)) != 0 {
		t.Fatalf("out = %#v", out)
	}
}

func TestBoloFormsInvalidInput(t *testing.T) {
	t.Parallel()
	executor := boloformsTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"boloforms.list_documents", map[string]any{"page": "bad"}},
		{"boloforms.send_template_for_signing", map[string]any{"documentId": "d", "signingType": "PDF_TEMPLATE"}},
		{"boloforms.send_template_for_signing", map[string]any{"documentId": "d", "signingType": "PDF_TEMPLATE", "signers": []any{map[string]any{"email": "a@b.c"}}}},
		{"boloforms.list_template_respondents", map[string]any{}},
		{"boloforms.get_form_responses", map[string]any{}},
	} {
		_, err := boloformsExecute(executor, test.action, test.input, boloformsTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := boloformsExecute(executor, "boloforms.unknown", map[string]any{}, boloformsTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBoloFormsUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"message":"nope"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := boloformsTestExecutor(server)
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "provider_error"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := boloformsExecute(executor, "boloforms.list_documents", map[string]any{}, boloformsTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	response = `{"data":{"documents":[{"documentId":"d1"}]}}`
	_, err := boloformsExecute(executor, "boloforms.list_documents", map[string]any{}, boloformsTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	response = `{"data":{"documents":"bad"}}`
	if _, err := boloformsExecute(executor, "boloforms.list_documents", map[string]any{}, boloformsTestCredentials); err != nil {
		t.Fatalf("non-array documents should be ignored: %v", err)
	}
}

func TestBoloFormsCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := boloformsTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := boloformsExecute(executor, "boloforms.list_documents", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBoloFormsIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"documents":[]}}`)
	})
	identity, err := boloformsTestExecutor(server).QueryIdentity(context.Background(), boloformsTestCredentials)
	if err != nil || identity != "boloforms" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"bad key"}`)
	})
	_, err = boloformsTestExecutor(server).QueryIdentity(context.Background(), boloformsTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
