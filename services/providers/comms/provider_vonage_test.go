package comms

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func vonageTestExecutor(server *httptest.Server) *vonageExecutor {
	return &vonageExecutor{client: server.Client(), baseURL: server.URL, reportsBaseURL: server.URL}
}

func TestVonageBalanceAndIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account/get-balance" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if user, pass, ok := r.BasicAuth(); !ok || user != "key" || pass != "secret" {
			t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"value":10.5,"autoReload":true}`)
	})
	executor := vonageTestExecutor(server)
	credentials := `{"apiKey":"key","apiSecret":"secret"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "vonage.get_balance",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get balance: %v", err)
	}
	record, _ := out.(map[string]any)
	if record["value"] != 10.5 || record["autoReload"] != true {
		t.Fatalf("out = %#v", out)
	}

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "vonage:key" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestVonageSendSMS(t *testing.T) {
	t.Parallel()
	var form map[string][]string
	response := `{"message-count":"1","messages":[{"status":"0","to":"15551234567","message-id":"m1","remaining-balance":"9.5","message-price":"0.1","network":"31010"}]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sms/json" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		form = r.PostForm
		_, _ = io.WriteString(w, response)
	})
	executor := vonageTestExecutor(server)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vonage.send_sms",
		Input: map[string]any{
			"from":                 "Acme",
			"to":                   "15551234567",
			"text":                 "hello",
			"ttl":                  float64(60000),
			"statusReportRequired": true,
			"clientRef":            "ref",
		},
		Credentials: `{"apiKey":"key","apiSecret":"secret"}`,
	})
	if err != nil {
		t.Fatalf("send sms: %v", err)
	}
	if form["from"][0] != "Acme" || form["ttl"][0] != "60000" || form["status-report-req"][0] != "true" || form["client-ref"][0] != "ref" {
		t.Fatalf("form = %v", form)
	}
	record, _ := out.(map[string]any)
	if record["messageCount"] != 1 {
		t.Fatalf("out = %#v", out)
	}
	messages, _ := record["messages"].([]any)
	message, _ := messages[0].(map[string]any)
	if message["messageId"] != "m1" || message["remainingBalance"] != "9.5" || message["network"] != "31010" || message["clientRef"] != nil {
		t.Fatalf("message = %#v", message)
	}

	for status, want := range map[string]string{
		"1":  "rate_limited",
		"2":  "invalid_input",
		"4":  "provider_error",
		"99": "provider_error",
	} {
		response = `{"messages":[{"status":"` + status + `","error-text":"failed"}]}`
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "vonage.send_sms",
			Input:       map[string]any{"from": "Acme", "to": "15551234567", "text": "hello"},
			Credentials: `{"apiKey":"key","apiSecret":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, want)
	}
}

func TestVonageSMSRecords(t *testing.T) {
	t.Parallel()
	var query map[string][]string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/reports/records" {
			t.Errorf("path = %q", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"records":[{"id":"r1","message_id":"m1","status":"delivered","items_count":1}],"request_id":"req","items_count":1,"cursor":"next","iv":"vector"}`)
	})
	executor := vonageTestExecutor(server)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vonage.list_sms_records",
		Input: map[string]any{
			"direction":        "outbound",
			"includeMessage":   true,
			"dateStart":        "2026-01-01T00:00:00Z",
			"showConcatenated": true,
		},
		Credentials: `{"apiKey":"key","apiSecret":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list records: %v", err)
	}
	for name, want := range map[string]string{
		"product": "SMS", "account_id": "key", "direction": "outbound",
		"include_message": "true", "show_concatenated": "true", "date_start": "2026-01-01T00:00:00Z",
	} {
		if got := query[name]; len(got) != 1 || got[0] != want {
			t.Errorf("query %s = %v, want %q", name, got, want)
		}
	}
	record, _ := out.(map[string]any)
	if record["requestId"] != "req" || record["nextCursor"] != "next" || record["iv"] != "vector" || record["itemsCount"] != 1 {
		t.Fatalf("out = %#v", out)
	}
	records, _ := record["records"].([]any)
	first, _ := records[0].(map[string]any)
	if first["recordId"] != "r1" || first["messageId"] != "m1" || first["status"] != "delivered" || first["from"] != nil {
		t.Fatalf("record = %#v", first)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "vonage.list_sms_records",
		Input:       map[string]any{"direction": "inbound", "showConcatenated": true},
		Credentials: `{"apiKey":"key","apiSecret":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
