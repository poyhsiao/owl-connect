package marketing

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const helloleadsDefinitionPayload = `{
	"organizationId": "org-1",
	"eventId": "event-1",
	"country": "IN",
	"mobileCode": "+91",
	"fields": [
		{"field":"name","label":"Name","type":"text field","mandatory":"1","placeholder":"Your name","cust":"1"},
		{"field":"email","label":"Email","type":"text field","mandatory":"true"},
		{"field":"mobile","label":"Mobile","type":"number"},
		{"field":"interests","label":"Interests","type":"multiselect","values":"a, b ,,"},
		{"field":"resume","label":"Resume","type":"file"},
		{"field":"secret","label":"Secret","type":"hidden","values":"hidden-value"},
		{"field":"bad","label":"","type":"text field"}
	]
}`

func helloleadsTestExecutor(t *testing.T, handler http.HandlerFunc) *helloleadsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHelloleadsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func helloleadsExecute(executor *helloleadsExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

// helloleadsHandler serves the form definition, recaptcha settings and submit
// endpoints, delegating the submit request to submit when provided.
func helloleadsHandler(t *testing.T, definition string, recaptcha bool, submit func(r *http.Request, form url.Values) (int, string)) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case helloleadsFormDefinitionPath:
			if r.URL.Query().Get("key") != "secret" {
				t.Errorf("definition key = %q", r.URL.Query().Get("key"))
			}
			_, _ = io.WriteString(w, definition)
		case helloleadsRecaptchaSettingsPath:
			if r.URL.Query().Get("organizationId") != "org-1" || r.URL.Query().Get("recaptchaSelection") != "v2" {
				t.Errorf("settings query = %v", r.URL.Query())
			}
			if recaptcha {
				_, _ = io.WriteString(w, `{"grecaptchaData":[{"siteKey":"x"}]}`)
			} else {
				_, _ = io.WriteString(w, `{"grecaptchaData":[]}`)
			}
		case helloleadsSubmitPath:
			if r.Method != http.MethodPost {
				t.Errorf("submit method = %s", r.Method)
			}
			if contentType := r.Header.Get("content-type"); !strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
				t.Errorf("submit content-type = %q", contentType)
			}
			_ = r.ParseForm()
			if submit == nil {
				_, _ = io.WriteString(w, `{"status":"success","message":"ok","data":{"visitorId":"v1"}}`)
				return
			}
			status, body := submit(r, r.PostForm)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}
}

func TestHelloleadsExecutorGetWebFormDefinition(t *testing.T) {
	t.Parallel()
	executor := helloleadsTestExecutor(t, helloleadsHandler(t, helloleadsDefinitionPayload, false, nil))

	out, err := helloleadsExecute(executor, "helloleads.get_web_form_definition", map[string]any{}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["organizationId"] != "org-1" || result["eventId"] != "event-1" || result["country"] != "IN" || result["mobileCode"] != "+91" {
		t.Fatalf("result = %#v", result)
	}
	if result["requiresRecaptcha"] != false {
		t.Fatalf("requiresRecaptcha = %#v", result["requiresRecaptcha"])
	}
	fields, _ := result["fields"].([]any)
	if len(fields) != 5 {
		t.Fatalf("fields = %#v", result["fields"])
	}
	first, _ := fields[0].(map[string]any)
	if first["type"] != "text" || first["required"] != true || first["placeholder"] != "Your name" || first["custom"] != true {
		t.Fatalf("first field = %#v", first)
	}
	interests, _ := fields[3].(map[string]any)
	if interests["acceptsMultiple"] != true {
		t.Fatalf("multiselect = %#v", interests)
	}
	options, _ := interests["options"].([]any)
	if len(options) != 2 || options[0] != "a" || options[1] != "b" {
		t.Fatalf("options = %#v", options)
	}
	resume, _ := fields[4].(map[string]any)
	if resume["allowsFileUpload"] != true {
		t.Fatalf("file = %#v", resume)
	}
}

func TestHelloleadsExecutorGetWebFormDefinitionRecaptcha(t *testing.T) {
	t.Parallel()
	executor := helloleadsTestExecutor(t, helloleadsHandler(t, helloleadsDefinitionPayload, true, nil))

	out, err := helloleadsExecute(executor, "helloleads.get_web_form_definition", map[string]any{}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["requiresRecaptcha"] != true {
		t.Fatalf("requiresRecaptcha = %#v", result["requiresRecaptcha"])
	}
}

func TestHelloleadsExecutorSubmitWebForm(t *testing.T) {
	t.Parallel()
	var submitted url.Values
	executor := helloleadsTestExecutor(t, helloleadsHandler(t, helloleadsDefinitionPayload, false, func(r *http.Request, form url.Values) (int, string) {
		submitted = form
		return http.StatusOK, `{"status":"success","message":"lead created","data":{"submissionAction":"created","leadFullName":"Jane","visitorId":"v1","userId":"u1","eventId":"e1"}}`
	}))

	out, err := helloleadsExecute(executor, "helloleads.submit_web_form", map[string]any{
		"countryCode": "+91",
		"values": map[string]any{
			"name":      "Jane",
			"email":     "jane@example.com",
			"mobile":    "9876543210",
			"interests": []any{"a", "b"},
		},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if submitted.Get("name") != "Jane" || submitted.Get("email") != "jane@example.com" {
		t.Fatalf("submitted = %v", submitted)
	}
	if submitted.Get("mobile") != "+919876543210" {
		t.Fatalf("mobile = %q", submitted.Get("mobile"))
	}
	if got := submitted["interests[]"]; len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("interests = %v", got)
	}
	if submitted.Get("secret") != "hidden-value" {
		t.Fatalf("hidden = %q", submitted.Get("secret"))
	}
	if submitted.Get("customlist") != `{"name":"Jane"}` {
		t.Fatalf("customlist = %q", submitted.Get("customlist"))
	}
	if submitted.Get("countryCode") != "+91" {
		t.Fatalf("countryCode = %q", submitted.Get("countryCode"))
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["successful"] != true || result["status"] != "success" || result["message"] != "lead created" {
		t.Fatalf("result = %#v", result)
	}
	if result["leadFullName"] != "Jane" || result["visitorId"] != "v1" || result["submissionAction"] != "created" {
		t.Fatalf("result = %#v", result)
	}
	if _, ok := result["raw"].(map[string]any); !ok {
		t.Fatalf("raw = %#v", result["raw"])
	}
}

func TestHelloleadsExecutorSubmitValidation(t *testing.T) {
	t.Parallel()
	executor := helloleadsTestExecutor(t, helloleadsHandler(t, helloleadsDefinitionPayload, false, nil))

	for name, input := range map[string]map[string]any{
		"missing values": {},
		"unknown field":  {"values": map[string]any{"nope": "x"}},
		"required":       {"values": map[string]any{"email": "   "}},
		"file value":     {"values": map[string]any{"email": "a@b.co", "resume": "data"}},
		"bad value type": {"values": map[string]any{"email": "a@b.co", "name": map[string]any{}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := helloleadsExecute(executor, "helloleads.submit_web_form", input, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestHelloleadsExecutorSubmitRecaptchaRejected(t *testing.T) {
	t.Parallel()
	executor := helloleadsTestExecutor(t, helloleadsHandler(t, helloleadsDefinitionPayload, true, nil))

	_, err := helloleadsExecute(executor, "helloleads.submit_web_form", map[string]any{"values": map[string]any{"email": "a@b.co"}}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestHelloleadsExecutorSubmitFailureStatus(t *testing.T) {
	t.Parallel()
	executor := helloleadsTestExecutor(t, helloleadsHandler(t, helloleadsDefinitionPayload, false, func(r *http.Request, form url.Values) (int, string) {
		return http.StatusOK, `{"status":"error","message":"rejected"}`
	}))

	_, err := helloleadsExecute(executor, "helloleads.submit_web_form", map[string]any{"values": map[string]any{"email": "a@b.co"}}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestHelloleadsExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := helloleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := helloleadsExecute(executor, "helloleads.get_web_form_definition", map[string]any{}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestHelloleadsExecutorInvalidFormDefinition(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ body, code string }{
		"no fields":     {`{"fields":[],"message":"bad key"}`, "invalid_input"},
		"fields absent": {`{}`, "invalid_input"},
		"malformed":     {`not json`, "provider_error"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := helloleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})

			_, err := helloleadsExecute(executor, "helloleads.get_web_form_definition", map[string]any{}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestHelloleadsExecutorRedactsAPIKeyFromTransportError(t *testing.T) {
	t.Parallel()

	const apiKey = "super-secret-key"
	executor := NewHelloleadsExecutor()
	executor.baseURL = "http://127.0.0.1:1"

	_, err := helloleadsExecute(executor, "helloleads.get_web_form_definition", map[string]any{}, `{"apiKey":"`+apiKey+`"}`)
	if err == nil {
		t.Fatal("expected a transport error")
	}
	if strings.Contains(err.Error(), apiKey) {
		t.Fatalf("transport error leaked the API key: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("transport error was not redacted: %v", err)
	}
}

func TestHelloleadsExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := helloleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := helloleadsExecute(executor, "helloleads.get_web_form_definition", map[string]any{}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
