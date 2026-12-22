package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const brandfetchTestCredentials = `{"apiKey":"secret"}`

func newBrandfetchTestExecutor(t *testing.T, handler http.HandlerFunc) *BrandfetchExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &BrandfetchExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestBrandfetchGetBrand(t *testing.T) {
	t.Parallel()

	executor := newBrandfetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/brands/example.com" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{
			"data": {
				"id": "brand-1",
				"name": "Example",
				"domain": "example.com",
				"claimed": true,
				"qualityScore": 82.5,
				"isNsfw": false,
				"logos": [{"type": "logo", "theme": "light", "formats": [{"src": "https://logo.test/l.svg", "format": "svg", "width": 100, "height": 40}]}],
				"colors": [{"hex": "#123456", "type": "accent", "brightness": 12}],
				"fonts": [{"name": "Inter", "type": "body"}],
				"images": [{"type": "banner", "formats": [{"src": "https://logo.test/b.png"}]}],
				"links": [{"name": "Website", "url": "https://example.com"}],
				"company": {"employees": 10},
				"unknown": "dropped"
			}
		}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "brandfetch.get_brand",
		Credentials: brandfetchTestCredentials,
		Input:       map[string]any{"identifier": "example.com"},
	})
	if err != nil {
		t.Fatalf("get_brand: %v", err)
	}

	record := out.(map[string]any)
	if record["id"] != "brand-1" || record["name"] != "Example" || record["claimed"] != true {
		t.Fatalf("record = %#v", record)
	}
	if record["qualityScore"] != 82.5 {
		t.Fatalf("qualityScore = %#v", record["qualityScore"])
	}
	if _, ok := record["unknown"]; ok {
		t.Fatalf("unknown field kept = %#v", record["unknown"])
	}
	logos := record["logos"].([]any)
	logo := logos[0].(map[string]any)
	if logo["type"] != "logo" || logo["theme"] != "light" {
		t.Fatalf("logo = %#v", logo)
	}
	format := logo["formats"].([]any)[0].(map[string]any)
	if format["src"] != "https://logo.test/l.svg" || format["width"] != float64(100) {
		t.Fatalf("format = %#v", format)
	}
	if colors := record["colors"].([]any); colors[0].(map[string]any)["hex"] != "#123456" {
		t.Fatalf("colors = %#v", colors)
	}
	if record["company"].(map[string]any)["employees"] != float64(10) {
		t.Fatalf("company = %#v", record["company"])
	}
}

func TestBrandfetchOmitsAbsentFields(t *testing.T) {
	t.Parallel()

	executor := newBrandfetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"brand-1","name":"  ","logos":[]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "brandfetch.get_brand",
		Credentials: brandfetchTestCredentials,
		Input:       map[string]any{"identifier": "example.com"},
	})
	if err != nil {
		t.Fatalf("get_brand: %v", err)
	}

	record := out.(map[string]any)
	if _, ok := record["name"]; ok {
		t.Fatalf("blank name kept = %#v", record["name"])
	}
	if logos, ok := record["logos"].([]any); !ok || len(logos) != 0 {
		t.Fatalf("logos = %#v", record["logos"])
	}
}

func TestBrandfetchGetTransactionInfo(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newBrandfetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/transactions" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"brand":{"id":"brand-2","domain":"merchant.test"}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "brandfetch.get_transaction_info",
		Credentials: brandfetchTestCredentials,
		Input:       map[string]any{"transactionLabel": "MERCHANT", "countryCode": "us"},
	})
	if err != nil {
		t.Fatalf("get_transaction_info: %v", err)
	}

	if body["transactionLabel"] != "MERCHANT" || body["countryCode"] != "US" {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["id"] != "brand-2" {
		t.Fatalf("output = %#v", out)
	}
}

func TestBrandfetchInputValidation(t *testing.T) {
	t.Parallel()

	executor := newBrandfetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{name: "missing identifier", actionID: "brandfetch.get_brand", input: map[string]any{}},
		{name: "blank identifier", actionID: "brandfetch.get_brand", input: map[string]any{"identifier": " "}},
		{name: "missing label", actionID: "brandfetch.get_transaction_info", input: map[string]any{"countryCode": "US"}},
		{name: "missing country", actionID: "brandfetch.get_transaction_info", input: map[string]any{"transactionLabel": "x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: brandfetchTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBrandfetchCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBrandfetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "brandfetch.get_brand",
			Credentials: credentials,
			Input:       map[string]any{"identifier": "example.com"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBrandfetchUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"message":"bad key"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusNotFound, body: `{"message":"missing"}`, code: "provider_error", want: http.StatusNotFound},
		{status: http.StatusBadRequest, body: `{"message":"bad"}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newBrandfetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "brandfetch.get_brand",
				Credentials: brandfetchTestCredentials,
				Input:       map[string]any{"identifier": "example.com"},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestBrandfetchInvalidResponses(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"array":  `[]`,
		"string": `"nope"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			executor := newBrandfetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "brandfetch.get_brand",
				Credentials: brandfetchTestCredentials,
				Input:       map[string]any{"identifier": "example.com"},
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestBrandfetchUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newBrandfetchTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "brandfetch.other",
		Credentials: brandfetchTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
