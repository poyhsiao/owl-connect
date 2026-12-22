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

func TestTwilioActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastQuery string
	var lastForm map[string][]string
	var lastMethod string
	var lastPath string
	var lastContentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod = r.Method
		lastPath = r.URL.Path
		lastContentType = r.Header.Get("content-type")
		lastQuery = r.URL.RawQuery
		if accept := r.Header.Get("accept"); accept != "application/json" {
			t.Errorf("accept = %q", accept)
		}
		if user, pass, ok := r.BasicAuth(); !ok || user != "AC1" || pass != "token" {
			t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		lastForm = r.PostForm
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied","code":20003}`)
			return
		}
		switch {
		case r.URL.Path == "/2010-04-01/Accounts/AC1.json":
			_, _ = io.WriteString(w, `{"sid":"AC1","friendly_name":"Acme","status":"active","type":"Full"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Messages.json" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"sid":"SM2","account_sid":"AC1","status":"queued","to":"+1","from":"+2","body":"hi"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Messages.json":
			_, _ = io.WriteString(w, `{"messages":[{"sid":"SM1","status":"delivered"}],"next_page_uri":"/next"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Messages/SM1.json":
			_, _ = io.WriteString(w, `{"sid":"SM1","account_sid":"AC1","status":"delivered","to":"+1","from":"+2","body":"hello"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Calls.json" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"sid":"CA2","status":"queued","duration":"0"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Calls.json":
			_, _ = io.WriteString(w, `{"calls":[{"sid":"CA1","duration":"5"}],"page":0,"page_size":50,"next_page_uri":null,"previous_page_uri":null}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Calls/CA1.json":
			_, _ = io.WriteString(w, `{"sid":"CA1","account_sid":"AC1","status":"completed","direction":"outbound-api","to":"+1","from":"+2","duration":"5","price":"-0.01","price_unit":"USD","start_time":"2026-01-01T00:00:00Z","end_time":"2026-01-01T00:00:05Z","date_created":"2026-01-01T00:00:00Z","date_updated":"2026-01-01T00:00:05Z","phone_number_sid":"PN1","parent_call_sid":null,"queue_time":"0","uri":"/2010-04-01/Accounts/AC1/Calls/CA1.json"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Usage/Records.json":
			_, _ = io.WriteString(w, `{"usage_records":[{"account_sid":"AC1","category":"sms","count":"2","count_unit":"messages","usage":"2","usage_unit":"messages","price":"0.10","price_unit":"USD","start_date":"2026-01-01","end_date":"2026-01-31"}],"page":0,"page_size":5,"next_page_uri":"/next"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &twilioExecutor{client: server.Client(), apiURL: server.URL + "/2010-04-01"}
	credentials := `{"accountSid":"AC1","authToken":"token"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twilio.get_account", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("get account: %v", err)
	}
	if out.(map[string]any)["friendlyName"] != "Acme" || out.(map[string]any)["accountSid"] != "AC1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twilio.list_messages",
		Input:       map[string]any{"to": "+1", "pageSize": float64(5)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if lastQuery != "PageSize=5&To=%2B1" {
		t.Fatalf("query = %q", lastQuery)
	}
	if messages := out.(map[string]any)["messages"].([]any); messages[0].(map[string]any)["messageSid"] != "SM1" {
		t.Fatalf("messages = %#v", messages)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twilio.list_usage_records",
		Input:       map[string]any{"category": "sms", "startDate": "2026-01-01", "endDate": "2026-02-01", "pageSize": float64(5)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list usage records: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/2010-04-01/Accounts/AC1/Usage/Records.json" {
		t.Fatalf("usage request = %s %s", lastMethod, lastPath)
	}
	if lastQuery != "Category=sms&EndDate=2026-02-01&PageSize=5&StartDate=2026-01-01" {
		t.Fatalf("usage query = %q", lastQuery)
	}
	if len(lastForm) != 0 || lastContentType != "" {
		t.Fatalf("usage body = %v, content-type = %q", lastForm, lastContentType)
	}
	usage := out.(map[string]any)
	record := usage["usageRecords"].([]any)[0].(map[string]any)
	if record["accountSid"] != "AC1" || record["category"] != "sms" || record["count"] != "2" || record["countUnit"] != "messages" || record["price"] != "0.10" || record["priceUnit"] != "USD" || record["startDate"] != "2026-01-01" || record["endDate"] != "2026-01-31" {
		t.Fatalf("usage record = %#v", record)
	}
	if usage["page"] != int64(0) || usage["pageSize"] != int64(5) || usage["nextPageUri"] != "/next" {
		t.Fatalf("usage page = %#v", usage)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twilio.send_message",
		Input:       map[string]any{"to": "+1", "from": "+2", "body": "hi"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("send message: %v", err)
	}
	if lastForm["To"][0] != "+1" || lastForm["From"][0] != "+2" || lastForm["Body"][0] != "hi" {
		t.Fatalf("form = %v", lastForm)
	}
	if lastContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("content-type = %q", lastContentType)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twilio.get_message",
		Input:       map[string]any{"messageSid": "SM1"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get message: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/2010-04-01/Accounts/AC1/Messages/SM1.json" || lastQuery != "" {
		t.Fatalf("message request = %s %s?%s", lastMethod, lastPath, lastQuery)
	}
	if len(lastForm) != 0 || lastContentType != "" {
		t.Fatalf("message body = %v, content-type = %q", lastForm, lastContentType)
	}
	message := out.(map[string]any)
	if message["messageSid"] != "SM1" || message["accountSid"] != "AC1" || message["status"] != "delivered" || message["to"] != "+1" || message["from"] != "+2" || message["body"] != "hello" {
		t.Fatalf("message = %#v", message)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twilio.create_call",
		Input:       map[string]any{"to": "+1", "from": "+2"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twilio.create_call",
		Input:       map[string]any{"to": "+1", "from": "+2", "url": "https://example.com", "twiml": "<Response/>"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twilio.create_call",
		Input:       map[string]any{"to": "+1", "from": "+2", "twiml": "<Response/>", "statusCallbackEvent": []any{"completed", "failed"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("create call: %v", err)
	}
	if len(lastForm["StatusCallbackEvent"]) != 2 {
		t.Fatalf("form = %v", lastForm)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twilio.list_calls",
		Input:       map[string]any{"startTime": "2026-01-01", "endTime": "2026-02-01"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("list calls: %v", err)
	}
	if lastQuery != "StartTime%3C=2026-02-01&StartTime%3E=2026-01-01" {
		t.Fatalf("query = %q", lastQuery)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twilio.get_call",
		Input:       map[string]any{"callSid": "CA1"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get call: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/2010-04-01/Accounts/AC1/Calls/CA1.json" || lastQuery != "" {
		t.Fatalf("call request = %s %s?%s", lastMethod, lastPath, lastQuery)
	}
	if len(lastForm) != 0 || lastContentType != "" {
		t.Fatalf("call body = %v, content-type = %q", lastForm, lastContentType)
	}
	call := out.(map[string]any)
	if call["callSid"] != "CA1" || call["accountSid"] != "AC1" || call["status"] != "completed" || call["direction"] != "outbound-api" || call["duration"] != "5" || call["price"] != "-0.01" || call["priceUnit"] != "USD" || call["phoneNumberSid"] != "PN1" || call["parentCallSid"] != nil || call["uri"] != "/2010-04-01/Accounts/AC1/Calls/CA1.json" {
		t.Fatalf("call = %#v", call)
	}

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twilio.get_account", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestTwilioIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		_, _ = io.WriteString(w, `{"sid":"AC1"}`)
	}))
	t.Cleanup(server.Close)
	executor := &twilioExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"accountSid":"AC1","authToken":"token"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "AC1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
