package productivity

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

func aftershipTestExecutor(t *testing.T, handler http.HandlerFunc) *aftershipExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &aftershipExecutor{client: server.Client(), baseURL: server.URL}
}

func aftershipExecute(executor *aftershipExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAftershipTrackingRequests(t *testing.T) {
	t.Parallel()
	var method, path string
	var query url.Values
	var body map[string]any
	var apiKey string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, apiKey = r.Method, r.URL.Path, r.URL.Query(), r.Header.Get("as-api-key")
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"data":{"id":"abc","tag":"Delivered"},"meta":{"code":200}}`)
	})
	executor := &aftershipExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"apiKey":"secret"}`

	out, err := aftershipExecute(executor, "aftership.get_tracking", map[string]any{"id": "abc", "fields": "tag", "lang": "en"}, credentials)
	if err != nil {
		t.Fatalf("get tracking: %v", err)
	}
	if method != http.MethodGet || path != "/trackings/abc" || query.Get("fields") != "tag" || query.Get("lang") != "en" || apiKey != "secret" {
		t.Fatalf("request = %s %s?%s key=%s", method, path, query.Encode(), apiKey)
	}
	if tracking, _ := out.(map[string]any)["tracking"].(map[string]any); tracking["tag"] != "Delivered" {
		t.Fatalf("out = %#v", out)
	}

	_, err = aftershipExecute(executor, "aftership.update_tracking", map[string]any{"id": "abc", "title": "Order"}, credentials)
	if err != nil {
		t.Fatalf("update tracking: %v", err)
	}
	if method != http.MethodPut || path != "/trackings/abc" || body["title"] != "Order" || body["id"] != nil {
		t.Fatalf("request = %s %s body=%v", method, path, body)
	}

	_, err = aftershipExecute(executor, "aftership.mark_tracking_completed", map[string]any{"id": "abc", "reason": "DELIVERED"}, credentials)
	if err != nil {
		t.Fatalf("mark completed: %v", err)
	}
	if method != http.MethodPost || path != "/trackings/abc/mark-as-completed" || body["reason"] != "DELIVERED" || body["id"] != nil {
		t.Fatalf("request = %s %s body=%v", method, path, body)
	}
}

func TestAftershipListAndErrorMapping(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"data":{"trackings":[{"id":"a"},{"id":"b"}],"pagination":{"total":2}},"meta":{"code":200}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/couriers" {
			if r.URL.Query().Get("active") != "true" || r.URL.Query().Get("slug") != "ups,dhl" {
				t.Errorf("couriers query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"data":{"couriers":[{"slug":"ups"}],"total":5},"meta":{}}`)
			return
		}
		if r.URL.Path == "/couriers/detect" {
			_, _ = io.WriteString(w, `{"data":{"couriers":[{"slug":"ups"}]},"meta":{}}`)
			return
		}
		if r.URL.Path == "/trackings" && (r.URL.Query().Get("tracking_numbers") != "a,b" || r.URL.Query().Get("limit") != "2") {
			t.Errorf("trackings query = %s", r.URL.RawQuery)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := &aftershipExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"apiKey":"secret"}`

	out, err := aftershipExecute(executor, "aftership.list_trackings", map[string]any{"limit": 2, "tracking_numbers": []any{"a", "b"}}, credentials)
	if err != nil {
		t.Fatalf("list trackings: %v", err)
	}
	result := out.(map[string]any)
	if len(result["trackings"].([]any)) != 2 || result["pagination"].(map[string]any)["total"] != float64(2) {
		t.Fatalf("out = %#v", out)
	}

	out, err = aftershipExecute(executor, "aftership.list_couriers", map[string]any{"active": true, "slug": []any{"ups", "dhl"}}, credentials)
	if err != nil {
		t.Fatalf("list couriers: %v", err)
	}
	if out.(map[string]any)["total"] != 5 {
		t.Fatalf("out = %#v", out)
	}

	if _, err := aftershipExecute(executor, "aftership.detect_couriers", map[string]any{"tracking_number": "1Z"}, credentials); err != nil {
		t.Fatalf("detect couriers: %v", err)
	}

	response = `{"meta":{"message":"bad tracking"}}`
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusUnprocessableEntity, "invalid_input"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := aftershipExecute(executor, "aftership.get_tracking", map[string]any{"id": "abc"}, credentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAftershipInvalidInput(t *testing.T) {
	t.Parallel()
	executor := aftershipTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"aftership.get_tracking", map[string]any{}},
		{"aftership.get_tracking", map[string]any{"id": ""}},
		{"aftership.update_tracking", map[string]any{"id": 42}},
		{"aftership.delete_tracking", map[string]any{}},
		{"aftership.detect_couriers", map[string]any{}},
	} {
		_, err := aftershipExecute(executor, test.action, test.input, credentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := aftershipExecute(executor, "aftership.unknown", nil, credentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAftershipCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := aftershipTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := aftershipExecute(executor, "aftership.list_trackings", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAftershipInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, response := range map[string]string{
		"missing meta":    `{"data":{}}`,
		"trackings array": `{"data":{"trackings":{}},"meta":{}}`,
		"couriers array":  `{"data":{"couriers":"x"},"meta":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := aftershipTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, response)
			})
			action, input := "aftership.get_tracking", map[string]any{"id": "abc"}
			if name == "trackings array" {
				action, input = "aftership.list_trackings", map[string]any{}
			}
			if name == "couriers array" {
				action, input = "aftership.list_couriers", map[string]any{}
			}
			_, err := aftershipExecute(executor, action, input, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}
