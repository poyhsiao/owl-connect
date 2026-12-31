package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/services/contract"
)

func tallyTriggerTestContext(t *testing.T) context.Context {
	t.Helper()
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	return laraveltest.New(t, laravel.Options{Config: cfg}).Context()
}

func tallyTriggerSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestTallyTriggerReconcileOptionsAndReceive(t *testing.T) {
	var mu sync.Mutex
	created := map[string]any{}
	aligned := map[string]any{}
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer tally-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/forms":
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			_, _ = w.Write([]byte(`{"items":[{"id":"form_1","name":"Contact"}],"hasMore":false,"page":` + strconv.Itoa(page) + `}`))
		case r.Method == http.MethodGet && r.URL.Path == "/webhooks":
			_, _ = w.Write([]byte(`{"webhooks":[],"hasMore":false,"page":1}`))
		case r.Method == http.MethodPost && r.URL.Path == "/webhooks":
			created = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&created)
			_, _ = w.Write([]byte(`{"id":"wh1"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/webhooks/wh1":
			aligned = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&aligned)
			_, _ = w.Write([]byte(`{"id":"wh1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/webhooks/wh1":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewTallyTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	subscription := map[string]any{}
	state := &contract.TriggerState{
		Subscription: subscription,
		SaveSubscription: func(value map[string]any, _ time.Time) error {
			subscription = value
			return nil
		},
	}
	base := func(active bool) contract.TriggerExecuteRequest {
		return contract.TriggerExecuteRequest{
			TriggerID: "tally.on_form_response", Operation: models.TriggerReconcile,
			Credentials: `{"apiKey":"tally-key"}`,
			Input: map[string]any{
				"config":         map[string]any{"formId": "form_1"},
				"endpointUrl":    "https://flow.example/hook",
				"callbackSecret": "cb-secret",
				"requestKey":     "tally-key-1",
				"active":         active,
			},
			State: state,
		}
	}

	options, err := executor.Execute(tallyTriggerTestContext(t), contract.TriggerExecuteRequest{
		TriggerID: "tally.on_form_response", Operation: models.TriggerOptions,
		Credentials: `{"apiKey":"tally-key"}`,
		Input:       map[string]any{"field": "formId"},
	})
	if err != nil {
		t.Fatalf("options err = %v", err)
	}
	list := options.([]map[string]any)
	if len(list) != 1 || list[0]["value"] != "form_1" || list[0]["label"] != "Contact" {
		t.Fatalf("options = %+v", list)
	}

	out, err := executor.Execute(tallyTriggerTestContext(t), base(true))
	if err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("reconcile = %+v err=%v", out, err)
	}
	if subscription["hookId"] != "wh1" || created["formId"] != "form_1" || created["signingSecret"] != "cb-secret" ||
		created["url"] != "https://flow.example/hook" || aligned["isEnabled"] != true {
		t.Fatalf("created = %+v aligned = %+v subscription = %+v", created, aligned, subscription)
	}

	state.Subscription = subscription
	body := []byte(`{"eventType":"FORM_RESPONSE","eventId":"evt_1","createdAt":"2026-01-01T00:00:00Z","data":{"formId":"form_1","submissionId":"sub_1","responseId":"res_1","fields":[{"key":"q1","type":"TEXT","label":"Name","value":"Ada","options":[]}]}}`)
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	receive := func(signature string, p map[string]any) (any, error) {
		return executor.Execute(tallyTriggerTestContext(t), contract.TriggerExecuteRequest{
			TriggerID: "tally.on_form_response", Operation: models.TriggerReceive,
			Input: map[string]any{
				"config":         map[string]any{"formId": "form_1"},
				"callbackSecret": "cb-secret",
				"headers":        map[string]string{"tally-signature": signature},
				"rawBody":        string(body),
				"payload":        p,
			},
			State: state,
		})
	}
	valid, err := receive(tallyTriggerSignature("cb-secret", body), payload)
	if err != nil {
		t.Fatalf("receive err = %v", err)
	}
	result := valid.(map[string]any)
	if result["outcome"] != "event" || result["dedupeKey"] != "evt_1" {
		t.Fatalf("receive = %+v", result)
	}
	response := result["outputs"].(map[string]any)["response"].(map[string]any)
	if response["eventId"] != "evt_1" || response["createdAt"] != "2026-01-01T00:00:00Z" || response["formId"] != "form_1" {
		t.Fatalf("response = %+v", response)
	}
	badSignature, err := receive(tallyTriggerSignature("wrong", body), payload)
	if err != nil || badSignature.(map[string]any)["status"] != http.StatusUnauthorized {
		t.Fatalf("bad signature = %+v err=%v", badSignature, err)
	}
	invalidFields := map[string]any{
		"eventType": "FORM_RESPONSE", "eventId": "evt_2", "createdAt": "2026-01-01T00:00:00Z",
		"data": map[string]any{"formId": "form_1", "submissionId": "sub_1", "responseId": "res_1",
			"fields": []any{map[string]any{"key": "", "type": "TEXT", "value": "x"}}},
	}
	badPayload, err := receive(tallyTriggerSignature("cb-secret", body), invalidFields)
	if err != nil || badPayload.(map[string]any)["status"] != http.StatusBadRequest {
		t.Fatalf("bad payload = %+v err=%v", badPayload, err)
	}
	missingLabel := map[string]any{
		"eventType": "FORM_RESPONSE", "eventId": "evt_3", "createdAt": "2026-01-01T00:00:00Z",
		"data": map[string]any{"formId": "form_1", "submissionId": "sub_1", "responseId": "res_1",
			"fields": []any{map[string]any{"key": "q1", "type": "TEXT", "value": "Ada"}}},
	}
	badLabel, err := receive(tallyTriggerSignature("cb-secret", body), missingLabel)
	if err != nil || badLabel.(map[string]any)["status"] != http.StatusBadRequest {
		t.Fatalf("missing label = %+v err=%v", badLabel, err)
	}
	// Tally signs JSON.stringify(parsedBody), normalizing numbers, escapes,
	// whitespace and HTML characters while preserving key order.
	canonical := []byte(`{"eventType":"FORM_RESPONSE","eventId":"evt_4","createdAt":"2026-01-01T00:00:00Z","n":1,"text":"A<b>","data":{"formId":"form_1","submissionId":"sub_1","responseId":"res_1","fields":[]}}`)
	nonCanonical := []byte(`{ "eventType" : "FORM_RESPONSE", "eventId": "evt_4", "createdAt": "2026-01-01T00:00:00Z", "n": 1.00, "text": "\u0041\u003cb\u003e", "data": { "formId": "form_1", "submissionId": "sub_1", "responseId": "res_1", "fields": [] } }`)
	var canonicalPayload map[string]any
	_ = json.Unmarshal(nonCanonical, &canonicalPayload)
	canonicalOut, err := executor.Execute(tallyTriggerTestContext(t), contract.TriggerExecuteRequest{
		TriggerID: "tally.on_form_response", Operation: models.TriggerReceive,
		Input: map[string]any{
			"config":         map[string]any{"formId": "form_1"},
			"callbackSecret": "cb-secret",
			"headers":        map[string]string{"tally-signature": tallyTriggerSignature("cb-secret", canonical)},
			"rawBody":        string(nonCanonical),
			"payload":        canonicalPayload,
		},
		State: state,
	})
	if err != nil || canonicalOut.(map[string]any)["dedupeKey"] != "evt_4" {
		t.Fatalf("canonical signature = %+v err=%v", canonicalOut, err)
	}
	ignored, err := receive(tallyTriggerSignature("cb-secret", body), map[string]any{"eventType": "FORM_VIEWED", "data": map[string]any{"formId": "form_1"}})
	if err != nil || ignored.(map[string]any)["outcome"] != "ignored" || !strings.Contains(ignored.(map[string]any)["reason"].(string), "not a form response") {
		t.Fatalf("ignored = %+v err=%v", ignored, err)
	}

	deactivated, err := executor.Execute(tallyTriggerTestContext(t), base(false))
	if err != nil || deactivated.(map[string]any)["outcome"] != "ready" || !deleted {
		t.Fatalf("deactivate = %+v err=%v deleted=%v", deactivated, err, deleted)
	}
}

func TestTallyTriggerCreateRejectionClearsCreatingState(t *testing.T) {
	reject := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/webhooks":
			_, _ = w.Write([]byte(`{"webhooks":[],"hasMore":false,"page":1}`))
		case r.Method == http.MethodPost && r.URL.Path == "/webhooks":
			if reject {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			_, _ = w.Write([]byte(`{"id":"wh1"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/webhooks/wh1":
			_, _ = w.Write([]byte(`{"id":"wh1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewTallyTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	subscription := map[string]any{}
	state := &contract.TriggerState{
		Subscription: subscription,
		SaveSubscription: func(value map[string]any, _ time.Time) error {
			subscription = value
			return nil
		},
	}
	base := contract.TriggerExecuteRequest{
		TriggerID: "tally.on_form_response", Operation: models.TriggerReconcile,
		Credentials: `{"apiKey":"tally-key"}`,
		Input: map[string]any{
			"config": map[string]any{"formId": "form_1"}, "endpointUrl": "https://flow.example/hook",
			"callbackSecret": "cb-secret", "requestKey": "tally-key-1", "active": true,
		},
		State: state,
	}
	ctx := tallyTriggerTestContext(t)
	if _, err := executor.Execute(ctx, base); err == nil {
		t.Fatal("expected 422 rejection")
	}
	state.Subscription = subscription
	if len(subscription) != 0 {
		t.Fatalf("creating flag was not cleared after permanent rejection: %+v", subscription)
	}
	reject = false
	if out, err := executor.Execute(ctx, base); err != nil || out.(map[string]any)["outcome"] != "ready" {
		t.Fatalf("retry after rejection = %+v err=%v", out, err)
	}
}
