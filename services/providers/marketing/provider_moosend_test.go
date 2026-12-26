package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const moosendTestCredentials = `{"apiKey":"moosend-secret"}`

func newMoosendTestExecutor(t *testing.T, handler http.HandlerFunc) *moosendExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMoosendExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMoosendListsAndSubscribers(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotQuery url.Values
	var gotBody map[string]any
	executor := newMoosendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.EscapedPath(), r.URL.Query()
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		_, _ = io.WriteString(w, `{"Context":{"MailingLists":[]}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "moosend.list_mailing_lists",
		Input:       map[string]any{"WithStatistics": true, "SortBy": "CreatedOn", "SortMethod": "DESC"},
		Credentials: moosendTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_mailing_lists: %v", err)
	}
	if out.(map[string]any)["Context"] == nil || gotQuery.Get("apikey") != "moosend-secret" || gotQuery.Get("WithStatistics") != "true" {
		t.Errorf("out=%#v query=%v", out, gotQuery)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "moosend.list_subscribers",
		Input:       map[string]any{"MailingListID": "list/1", "Status": "Subscribed", "Page": float64(2)},
		Credentials: moosendTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_subscribers: %v", err)
	}
	if gotPath != "/lists/list%2F1/subscribers/Subscribed.json" || gotQuery.Get("Page") != "2" {
		t.Errorf("path=%s query=%v", gotPath, gotQuery)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "moosend.get_subscriber_by_email",
		Input:       map[string]any{"MailingListID": "l1", "Email": "a@example.com"},
		Credentials: moosendTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_subscriber_by_email: %v", err)
	}
	if gotPath != "/subscribers/l1/view.json" || gotQuery.Get("Email") != "a@example.com" {
		t.Errorf("path=%s query=%v", gotPath, gotQuery)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moosend.add_subscriber",
		Input: map[string]any{
			"MailingListID": "l1", "Email": "a@example.com", "Name": "A", "Tags": []any{"vip"},
		},
		Credentials: moosendTestCredentials,
	})
	if err != nil {
		t.Fatalf("add_subscriber: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/subscribers/l1/subscribe.json" || gotBody["Email"] != "a@example.com" {
		t.Errorf("request=%s %s body=%#v", gotMethod, gotPath, gotBody)
	}
}

func TestMoosendErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMoosendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"Code":1,"Error":"invalid apikey moosend-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moosend.list_subscribers", Input: map[string]any{}, Credentials: moosendTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moosend.list_mailing_lists", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moosend.unknown", Credentials: moosendTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moosend.list_mailing_lists", Credentials: moosendTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "moosend-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
