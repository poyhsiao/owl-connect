package marketing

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

const cardlyTestCredentials = `{"apiKey":"secret"}`

func newCardlyTestExecutor(t *testing.T, handler http.HandlerFunc) *cardlyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCardlyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCardlyGetBalance(t *testing.T) {
	t.Parallel()

	executor := newCardlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account/balance" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("API-Key"); got != "secret" {
			t.Errorf("API-Key = %q", got)
		}
		_, _ = io.WriteString(w, `{"state":{"success":true,"code":200,"message":"ok"},"data":{"balance":12.5,"giftCredit":{"balance":3,"currency":"AUD"}}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cardly.get_balance", Credentials: cardlyTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_balance: %v", err)
	}
	result := out.(map[string]any)
	if result["balance"] != float64(12.5) {
		t.Fatalf("balance = %#v", result["balance"])
	}
	credit := result["giftCredit"].(map[string]any)
	if credit["balance"] != float64(3) || credit["currency"] != "AUD" {
		t.Fatalf("giftCredit = %#v", credit)
	}
	if result["raw"].(map[string]any)["state"].(map[string]any)["success"] != true {
		t.Fatalf("raw = %#v", result["raw"])
	}
}

func TestCardlyListMediaQuery(t *testing.T) {
	t.Parallel()

	var query url.Values
	executor := newCardlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/media" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"state":{"success":true},"data":{"results":[{"id":"media-1"},"raw-value"],"meta":{"limit":5,"offset":2,"total":10}}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cardly.list_media", Credentials: cardlyTestCredentials,
		Input: map[string]any{
			"limit": float64(5), "offset": float64(2), "effectiveTimeGte": "2026-01-01 00:00:00",
		},
	})
	if err != nil {
		t.Fatalf("list_media: %v", err)
	}
	if query.Get("limit") != "5" || query.Get("offset") != "2" ||
		query.Get("effectiveTime.gte") != "2026-01-01 00:00:00" {
		t.Fatalf("query = %v", query)
	}
	result := out.(map[string]any)
	results := result["results"].([]any)
	if len(results) != 2 || results[1].(map[string]any)["value"] != "raw-value" {
		t.Fatalf("results = %#v", results)
	}
	meta := result["meta"].(map[string]any)
	if meta["limit"] != float64(5) || meta["offset"] != float64(2) || meta["total"] != float64(10) {
		t.Fatalf("meta = %#v", meta)
	}
}

func TestCardlyEchoRedactsSecrets(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newCardlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/echo" || r.URL.Query().Get("test") != "ping" {
			t.Errorf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"state":{"success":true},"data":{"method":"POST","url":"https://api.card.ly/v2/echo","headers":{"api-key":"secret","x-request-id":"abc","authorization":"Bearer x"},"params":{"test":"ping"},"body":{"hello":"world"}}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cardly.echo", Credentials: cardlyTestCredentials,
		Input: map[string]any{"test": "ping", "body": map[string]any{"hello": "world"}},
	})
	if err != nil {
		t.Fatalf("echo: %v", err)
	}
	if body["hello"] != "world" {
		t.Fatalf("body = %#v", body)
	}
	result := out.(map[string]any)
	headers := result["headers"].(map[string]any)
	if headers["api-key"] != "[redacted]" || headers["authorization"] != "[redacted]" || headers["x-request-id"] != "abc" {
		t.Fatalf("headers = %#v", headers)
	}
	rawHeaders := result["raw"].(map[string]any)["data"].(map[string]any)["headers"].(map[string]any)
	if rawHeaders["api-key"] != "[redacted]" {
		t.Fatalf("raw headers = %#v", rawHeaders)
	}
	if result["method"] != "POST" || result["url"] != "https://api.card.ly/v2/echo" {
		t.Fatalf("output = %#v", result)
	}
}

func TestCardlyInputErrors(t *testing.T) {
	t.Parallel()

	executor := newCardlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"non-integer limit", "cardly.list_fonts", map[string]any{"limit": "5"}},
		{"non-integer offset", "cardly.list_credit_history", map[string]any{"offset": 1.5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: cardlyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestCardlyUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		code   string
		want   int
	}{
		{http.StatusBadRequest, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			executor := newCardlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"state":{"message":"upstream rejected"}}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "cardly.get_balance", Credentials: cardlyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestCardlyInvalidJSON(t *testing.T) {
	t.Parallel()

	executor := newCardlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cardly.get_balance", Credentials: cardlyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestCardlyCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCardlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "cardly.get_balance", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
