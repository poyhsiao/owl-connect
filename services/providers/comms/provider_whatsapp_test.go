package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const whatsappTestCredentials = `{"apiKey":"wa-secret","wabaId":"waba-1"}`

func newWhatsappTestExecutor(t *testing.T, handler http.HandlerFunc) *whatsappExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWhatsappExecutor(func(_ context.Context, _ *models.RuntimeToken, _ int64) (*models.FileRecord, []byte, error) {
		mime := "image/png"
		return &models.FileRecord{Filename: "pic.png", Mime: &mime}, []byte("png-bytes"), nil
	})
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWhatsappActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotQuery, gotFields, gotAuth, gotBody, gotUploadBody string
	executor := newWhatsappTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotFields, gotAuth = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.URL.Query().Get("fields"), r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		if gotPath == "/pn1/media" {
			gotUploadBody = string(raw)
		}
		switch {
		case gotPath == "/waba-1/phone_numbers":
			_, _ = w.Write([]byte(`{"data":[{"id":"pn1","display_phone_number":"+15550001111"}]}`))
		case gotPath == "/pn1":
			_, _ = w.Write([]byte(`{"id":"pn1","verified_name":"Acme"}`))
		case gotPath == "/pn1/whatsapp_business_profile":
			_, _ = w.Write([]byte(`{"data":[{"messaging_product":"whatsapp","about":"Hi"}]}`))
		case gotPath == "/waba-1/message_templates" && gotMethod == http.MethodGet:
			_, _ = w.Write([]byte(`{"data":[{"id":"t1","name":"hello","status":"APPROVED"}]}`))
		case gotPath == "/waba-1/message_templates" && gotMethod == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":"t2","status":"PENDING","category":"UTILITY"}`))
		case gotPath == "/waba-1/message_templates" && gotMethod == http.MethodDelete:
			_, _ = w.Write([]byte(`{"success":true}`))
		case gotPath == "/t1":
			_, _ = w.Write([]byte(`{"id":"t1","name":"hello","status":"APPROVED"}`))
		case gotPath == "/waba-1" && strings.Contains(gotQuery, "pricing_analytics"):
			_, _ = w.Write([]byte(`{"pricing_analytics":{"data":[{"data_points":[{"start":1,"end":2,"cost":0.5}]}]}}`))
		case gotPath == "/waba-1" && strings.Contains(gotQuery, "analytics"):
			_, _ = w.Write([]byte(`{"analytics":{"granularity":"DAY","data_points":[{"start":1,"end":2,"sent":10}]}}`))
		case gotPath == "/waba-1/template_analytics":
			_, _ = w.Write([]byte(`{"data":[{"waba_timezone":"UTC","data_points":[{"template_id":"t1","sent":3}]}]}`))
		case gotPath == "/pn1/messages":
			_, _ = w.Write([]byte(`{"contacts":[{"input":"+1555","wa_id":"1555"}],"messages":[{"id":"wamid.1"}]}`))
		case gotPath == "/pn1/media" && gotMethod == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":"media-1"}`))
		case gotPath == "/media-1":
			_, _ = w.Write([]byte(`{"id":"media-1","url":"https://example/media","mime_type":"image/png"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	call := func(action string, input map[string]any) map[string]any {
		t.Helper()
		req := contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: whatsappTestCredentials,
		}
		if action == "whatsapp.upload_media" {
			req.Token = &models.RuntimeToken{}
		}
		out, err := executor.Execute(context.Background(), req)
		if err != nil {
			t.Fatalf("%s: %v (path=%s query=%s body=%s)", action, err, gotPath, gotQuery, gotBody)
		}
		return out.(map[string]any)
	}
	if gotAuth != "" {
		t.Fatalf("unexpected initial auth=%s", gotAuth)
	}

	out := call("whatsapp.get_phone_numbers", map[string]any{})
	if gotPath != "/waba-1/phone_numbers" || gotAuth != "Bearer wa-secret" || len(out["phone_numbers"].([]any)) != 1 {
		t.Fatalf("get_phone_numbers: out=%#v path=%s", out, gotPath)
	}
	if out := call("whatsapp.get_phone_number", map[string]any{"phone_number_id": "pn1"}); out["verified_name"] != "Acme" {
		t.Fatalf("get_phone_number: %#v", out)
	}
	if out := call("whatsapp.get_business_profile", map[string]any{"phone_number_id": "pn1"}); out["about"] != "Hi" {
		t.Fatalf("get_business_profile: %#v", out)
	}
	if out := call("whatsapp.get_message_templates", map[string]any{}); len(out["templates"].([]any)) != 1 {
		t.Fatalf("get_message_templates: %#v", out)
	}
	if out := call("whatsapp.get_template_status", map[string]any{"template_id": "t1"}); out["status"] != "APPROVED" {
		t.Fatalf("get_template_status: %#v", out)
	}
	if out := call("whatsapp.create_message_template", map[string]any{
		"name": "hello", "category": "UTILITY", "language": "en_US", "components": []any{},
	}); out["id"] != "t2" {
		t.Fatalf("create_message_template: %#v", out)
	}
	if out := call("whatsapp.delete_message_template", map[string]any{"name": "hello"}); out["success"] != true {
		t.Fatalf("delete_message_template: %#v", out)
	}
	if out := call("whatsapp.get_message_analytics", map[string]any{"start": 1000, "end": 2000}); len(out["data_points"].([]any)) != 1 || !strings.Contains(gotFields, "analytics.start(1000).end(2000)") {
		t.Fatalf("get_message_analytics: out=%#v fields=%s", out, gotFields)
	}
	if out := call("whatsapp.get_pricing_analytics", map[string]any{"start": 1000, "end": 2000}); len(out["data_points"].([]any)) != 1 {
		t.Fatalf("get_pricing_analytics: out=%#v", out)
	}
	if out := call("whatsapp.get_template_analytics", map[string]any{"template_ids": []any{"t1"}}); out["waba_timezone"] != "UTC" || !strings.Contains(gotQuery, "template_ids=%5Bt1%5D") {
		t.Fatalf("get_template_analytics: out=%#v query=%s", out, gotQuery)
	}

	messageInputs := map[string]map[string]any{
		"whatsapp.send_message":             {"phone_number_id": "pn1", "to_number": "+1555", "text": "hi"},
		"whatsapp.send_template_message":    {"phone_number_id": "pn1", "to_number": "+1555", "template_name": "hello"},
		"whatsapp.send_media":               {"phone_number_id": "pn1", "to_number": "+1555", "media_type": "image", "link": "https://example/a.png"},
		"whatsapp.send_media_by_id":         {"phone_number_id": "pn1", "to_number": "+1555", "media_type": "image", "media_id": "media-1"},
		"whatsapp.send_location":            {"phone_number_id": "pn1", "to_number": "+1555", "latitude": 1.0, "longitude": 2.0, "name": "HQ", "address": "Main"},
		"whatsapp.send_contacts":            {"phone_number_id": "pn1", "to_number": "+1555", "contacts": []any{map[string]any{"name": map[string]any{"formatted_name": "Ada"}}}},
		"whatsapp.send_interactive_buttons": {"phone_number_id": "pn1", "to_number": "+1555", "body_text": "Pick", "buttons": []any{map[string]any{"id": "b1", "title": "Yes"}}},
		"whatsapp.send_interactive_list":    {"phone_number_id": "pn1", "to_number": "+1555", "body_text": "Pick", "button_text": "Open", "sections": []any{map[string]any{"title": "S"}}},
	}
	for action, input := range messageInputs {
		out := call(action, input)
		if gotPath != "/pn1/messages" || gotMethod != http.MethodPost || len(out["messages"].([]any)) != 1 {
			t.Fatalf("%s: out=%#v path=%s body=%s", action, out, gotPath, gotBody)
		}
		var sent map[string]any
		_ = json.Unmarshal([]byte(gotBody), &sent)
		if sent["messaging_product"] != "whatsapp" || sent["to"] != "+1555" {
			t.Fatalf("%s: body=%s", action, gotBody)
		}
	}

	if out := call("whatsapp.get_media_info", map[string]any{"media_id": "media-1"}); out["mime_type"] != "image/png" {
		t.Fatalf("get_media_info: %#v", out)
	}
	if out := call("whatsapp.upload_media", map[string]any{
		"phone_number_id": "pn1", "media_type": "image",
		"file": map[string]any{"fileId": "1"},
	}); out["id"] != "media-1" || !strings.Contains(gotUploadBody, "png-bytes") {
		t.Fatalf("upload_media: out=%#v body=%s", out, gotUploadBody)
	}
}

func TestWhatsappValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWhatsappTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":190,"message":"invalid wa-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "whatsapp.send_message", Input: map[string]any{"phone_number_id": "pn1"},
		Credentials: whatsappTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "whatsapp.get_message_analytics",
		Input:       map[string]any{"start": 2000, "end": 1000},
		Credentials: whatsappTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "whatsapp.get_media_info", Input: map[string]any{"media_id": "media-1"},
		Credentials: whatsappTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wa-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "whatsapp.get_media_info", Input: map[string]any{"media_id": "media-1"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "whatsapp.unknown", Credentials: whatsappTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
