package ai

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

// BDD trigger-subscriptions.feature scenario 9
// BDD triggers-files-mcp.feature scenario 7
func TestFirefliesSourceSignatureAndMeetingAccess(t *testing.T) {
	accessible := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var request map[string]any
		_ = json.Unmarshal(raw, &request)
		w.Header().Set("content-type", "application/json")
		if accessible {
			_, _ = w.Write([]byte(`{"data":{"transcript":{"id":"m1"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"errors":[{"extensions":{"code":"not_in_team"}}]}`))
	}))
	defer server.Close()

	executor := NewFirefliesTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	now := time.Unix(1700000000, 0)
	credentials := `{"apiKey":"fireflies-key"}`

	initialized, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "fireflies.on_meeting_ready", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "initialize",
			"input": map[string]any{
				"kind": "fireflies", "version": float64(1), "name": "Source", "connectionId": "conn",
				"teamId": nil, "signingSecret": "secret", "eventTypes": []any{"meeting.transcribed"},
			},
		},
		ProviderAccountID: "acc1", Credentials: credentials, Now: now,
	})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	source := initialized.(map[string]any)["source"].(contract.TriggerSourceConfiguration)
	source.Secrets = map[string]any{"signingSecret": "secret"}
	source.State["verifiedAt"] = now.UnixMilli()

	body := []byte(`{"event":"meeting.transcribed","meeting_id":"m1","timestamp":1700000000}`)
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write(body)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	receive := func() (any, error) {
		return executor.Execute(context.Background(), contract.TriggerExecuteRequest{
			TriggerID: "fireflies.on_meeting_ready", Operation: models.TriggerSource,
			Input: map[string]any{
				"action": "receive", "source": source,
				"headers": map[string]any{"x-hub-signature": signature},
				"rawBody": base64.StdEncoding.EncodeToString(body),
			},
			ProviderAccountID: "acc1", Credentials: credentials, Now: now,
		})
	}
	received, err := receive()
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	event := received.(map[string]any)["event"].(map[string]any)
	if event["type"] != "meeting.transcribed" || event["payload"].(map[string]any)["meetingId"] != "m1" {
		t.Fatalf("event = %+v", event)
	}
	ordering, ok := event["ordering"].(map[string]any)
	if !ok || ordering["key"] != `["meeting.transcribed","m1"]` {
		t.Fatalf("ordering = %+v", event["ordering"])
	}

	accessible = false
	inaccessible, err := receive()
	if err != nil {
		t.Fatalf("inaccessible receive: %v", err)
	}
	if response := inaccessible.(map[string]any)["response"].(contract.TriggerSourceResponse); response.Status != 200 {
		t.Fatalf("inaccessible result = %+v", inaccessible)
	}
}

func TestFirefliesSharedReceivePayloadConvention(t *testing.T) {
	executor := NewFirefliesTriggerExecutor()
	valid := map[string]any{"deliveryId": "d1", "body": map[string]any{"event": "meeting.transcribed"}}
	result, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		Operation: models.TriggerReceive,
		Input:     map[string]any{"payload": valid},
	})
	if err != nil {
		t.Fatalf("valid receive: %v", err)
	}
	if result.(map[string]any)["dedupeKey"] != "d1" {
		t.Fatalf("outcome = %+v", result)
	}
	_, err = executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		Operation: models.TriggerReceive,
		Input:     map[string]any{"payload": map[string]any{"deliveryId": "d1"}},
	})
	if err == nil || !strings.Contains(err.Error(), "Invalid shared fireflies event.") {
		t.Fatalf("invalid receive error = %v", err)
	}
}
