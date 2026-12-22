package security

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const abuseipdbTestCredentials = `{"apiKey":"test-key"}`

func newAbuseipdbTestExecutor(t *testing.T, handler http.HandlerFunc) *abuseipdbExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAbuseipdbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func assertAbuseipdbError(t *testing.T, err error, code string, status int) {
	t.Helper()

	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Code != code || runtimeError.Status != status {
		t.Fatalf("error = %v, want runtime code %q with status %d", err, code, status)
	}
}

func TestAbuseipdbCheckIP(t *testing.T) {
	t.Parallel()

	var gotKey, gotQuery string
	executor := newAbuseipdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery = r.Header.Get("Key"), r.URL.RawQuery
		if r.URL.Path != "/check" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":{
			"ipAddress":"8.8.8.8","isPublic":true,"ipVersion":4,
			"abuseConfidenceScore":12,"totalReports":3,"numDistinctUsers":2,
			"countryCode":"US","usageType":"Data Center","isp":"Google",
			"domain":"google.com","hostnames":["dns.google"],"lastReportedAt":"2026-01-01T00:00:00Z",
			"reports":[{"reportedAt":"2026-01-01","comment":"scan","categories":[18,22],
				"reporterId":7,"reporterCountryCode":"DE","reporterCountryName":"Germany"}]
		}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "abuseipdb.check_ip",
		Input:       map[string]any{"ipAddress": "8.8.8.8", "maxAgeInDays": 30, "verbose": true},
		Credentials: abuseipdbTestCredentials,
	})
	if err != nil {
		t.Fatalf("check_ip: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("Key header = %q, want test-key", gotKey)
	}
	if gotQuery != "ipAddress=8.8.8.8&maxAgeInDays=30&verbose=true" {
		t.Fatalf("query = %q", gotQuery)
	}

	result := out.(map[string]any)
	summary := result["ip"].(map[string]any)
	if summary["ipAddress"] != "8.8.8.8" || summary["abuseConfidenceScore"] != 12 || summary["isPublic"] != true {
		t.Fatalf("summary = %#v", summary)
	}
	if hostnames := summary["hostnames"].([]string); len(hostnames) != 1 || hostnames[0] != "dns.google" {
		t.Fatalf("hostnames = %#v", hostnames)
	}
	reports := result["reports"].([]any)
	if len(reports) != 1 {
		t.Fatalf("reports = %#v", reports)
	}
	report := reports[0].(map[string]any)
	if report["reporterCountryCode"] != "DE" || report["reporterId"] != 7 {
		t.Fatalf("report = %#v", report)
	}
	if categories := report["categories"].([]int); len(categories) != 2 || categories[1] != 22 {
		t.Fatalf("categories = %#v", categories)
	}
}

func TestAbuseipdbCheckIPWithoutVerboseHasNoReports(t *testing.T) {
	t.Parallel()

	executor := newAbuseipdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("verbose") {
			t.Errorf("verbose query = %q", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `{"data":{
			"ipAddress":"8.8.8.8","isPublic":true,"ipVersion":4,"abuseConfidenceScore":0,
			"totalReports":0,"numDistinctUsers":0,"countryCode":"","usageType":null,
			"isp":"Google","domain":"google.com","hostnames":null,"lastReportedAt":null
		}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "abuseipdb.check_ip",
		Input:       map[string]any{"ipAddress": "8.8.8.8"},
		Credentials: abuseipdbTestCredentials,
	})
	if err != nil {
		t.Fatalf("check_ip: %v", err)
	}

	result := out.(map[string]any)
	if result["reports"] != nil {
		t.Fatalf("reports = %#v, want nil", result["reports"])
	}
	summary := result["ip"].(map[string]any)
	if summary["countryCode"] != nil || summary["usageType"] != nil || summary["lastReportedAt"] != nil {
		t.Fatalf("nullable summary fields = %#v", summary)
	}
	if hostnames := summary["hostnames"].([]string); len(hostnames) != 0 {
		t.Fatalf("hostnames = %#v, want empty", hostnames)
	}
}

func TestAbuseipdbGetReports(t *testing.T) {
	t.Parallel()

	var gotQuery string
	executor := newAbuseipdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if r.URL.Path != "/reports" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":{
			"results":[{"reportedAt":"2026-01-01","comment":"brute force","categories":[18],
				"reporterId":1,"reporterCountryCode":null,"reporterCountryName":""}],
			"total":10,"page":2,"count":1,"perPage":25,"lastPage":4,
			"nextPageUrl":" https://api.abuseipdb.com/next ","previousPageUrl":null
		}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "abuseipdb.get_reports",
		Input:       map[string]any{"ipAddress": "2001:4860:4860::8888", "maxAgeInDays": 7, "page": 2, "perPage": 25},
		Credentials: abuseipdbTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_reports: %v", err)
	}
	if gotQuery != "ipAddress=2001%3A4860%3A4860%3A%3A8888&maxAgeInDays=7&page=2&perPage=25" {
		t.Fatalf("query = %q", gotQuery)
	}

	result := out.(map[string]any)
	reports := result["reports"].([]any)
	if len(reports) != 1 {
		t.Fatalf("reports = %#v", reports)
	}
	report := reports[0].(map[string]any)
	if report["reporterCountryCode"] != nil || report["reporterCountryName"] != nil {
		t.Fatalf("nullable report fields = %#v", report)
	}
	pagination := result["pagination"].(map[string]any)
	if pagination["total"] != 10 || pagination["lastPage"] != 4 {
		t.Fatalf("pagination = %#v", pagination)
	}
	if pagination["nextPageUrl"] != "https://api.abuseipdb.com/next" || pagination["previousPageUrl"] != nil {
		t.Fatalf("pagination urls = %#v", pagination)
	}
}

func TestAbuseipdbCheckBlock(t *testing.T) {
	t.Parallel()

	var gotQuery string
	executor := newAbuseipdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if r.URL.Path != "/check-block" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":{
			"networkAddress":"1.2.3.0","netmask":"255.255.255.0","minAddress":"1.2.3.1",
			"maxAddress":"1.2.3.254","numPossibleHosts":254,"addressSpaceDesc":"Example",
			"reportedAddresses":[{"ipAddress":"1.2.3.4","numReports":2,
				"mostRecentReport":"2026-01-02T00:00:00Z","abuseConfidenceScore":50,"countryCode":"US"}]
		}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "abuseipdb.check_block",
		Input:       map[string]any{"network": "1.2.3.0/24", "maxAgeInDays": 90},
		Credentials: abuseipdbTestCredentials,
	})
	if err != nil {
		t.Fatalf("check_block: %v", err)
	}
	if gotQuery != "maxAgeInDays=90&network=1.2.3.0%2F24" {
		t.Fatalf("query = %q", gotQuery)
	}

	result := out.(map[string]any)
	block := result["block"].(map[string]any)
	if block["networkAddress"] != "1.2.3.0" || block["numPossibleHosts"] != 254 {
		t.Fatalf("block = %#v", block)
	}
	addresses := result["reportedAddresses"].([]any)
	if len(addresses) != 1 {
		t.Fatalf("reportedAddresses = %#v", addresses)
	}
	address := addresses[0].(map[string]any)
	if address["ipAddress"] != "1.2.3.4" || address["abuseConfidenceScore"] != 50 {
		t.Fatalf("address = %#v", address)
	}
}

func TestAbuseipdbBlacklist(t *testing.T) {
	t.Parallel()

	var gotQuery string
	executor := newAbuseipdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if r.URL.Path != "/blacklist" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"meta":{"generatedAt":"2026-12-20T00:00:00Z"},
			"data":[{"ipAddress":"9.9.9.9","countryCode":"US","abuseConfidenceScore":100,"extra":true}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "abuseipdb.blacklist",
		Input: map[string]any{
			"limit": 5, "ipVersion": 4, "confidenceMinimum": 90,
			"onlyCountries": []any{"US", "DE"}, "exceptCountries": []string{"CN"},
		},
		Credentials: abuseipdbTestCredentials,
	})
	if err != nil {
		t.Fatalf("blacklist: %v", err)
	}
	if gotQuery != "confidenceMinimum=90&exceptCountries=CN&ipVersion=4&limit=5&onlyCountries=US%2CDE" {
		t.Fatalf("query = %q", gotQuery)
	}

	result := out.(map[string]any)
	if result["generatedAt"] != "2026-12-20T00:00:00Z" {
		t.Fatalf("generatedAt = %#v", result["generatedAt"])
	}
	entries := result["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["extra"] != true {
		t.Fatalf("entries = %#v", entries)
	}
}

func TestAbuseipdbInputValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		action string
		input  map[string]any
	}{
		{name: "missing ipAddress", action: "abuseipdb.check_ip", input: map[string]any{}},
		{name: "invalid ipAddress", action: "abuseipdb.check_ip", input: map[string]any{"ipAddress": "not-an-ip"}},
		{name: "maxAgeInDays too small", action: "abuseipdb.check_ip", input: map[string]any{"ipAddress": "8.8.8.8", "maxAgeInDays": 0}},
		{name: "maxAgeInDays too large", action: "abuseipdb.check_ip", input: map[string]any{"ipAddress": "8.8.8.8", "maxAgeInDays": 366}},
		{name: "verbose not boolean", action: "abuseipdb.check_ip", input: map[string]any{"ipAddress": "8.8.8.8", "verbose": "yes"}},
		{name: "page below one", action: "abuseipdb.get_reports", input: map[string]any{"ipAddress": "8.8.8.8", "page": 0}},
		{name: "perPage not integer", action: "abuseipdb.get_reports", input: map[string]any{"ipAddress": "8.8.8.8", "perPage": 1.5}},
		{name: "invalid network", action: "abuseipdb.check_block", input: map[string]any{"network": "1.2.3.0"}},
		{name: "network prefix out of range", action: "abuseipdb.check_block", input: map[string]any{"network": "1.2.3.0/33"}},
		{name: "ipVersion not supported", action: "abuseipdb.blacklist", input: map[string]any{"ipVersion": 5}},
		{name: "confidenceMinimum too large", action: "abuseipdb.blacklist", input: map[string]any{"confidenceMinimum": 101}},
		{name: "limit below one", action: "abuseipdb.blacklist", input: map[string]any{"limit": 0}},
		{name: "country filter not array", action: "abuseipdb.blacklist", input: map[string]any{"onlyCountries": "US"}},
		{name: "country code too long", action: "abuseipdb.blacklist", input: map[string]any{"exceptCountries": []any{"USA"}}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAbuseipdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       test.input,
				Credentials: abuseipdbTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
		})
	}
}

func TestAbuseipdbCredentialErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		credentials string
	}{
		{name: "missing credential", credentials: ""},
		{name: "whitespace credential", credentials: "  "},
		{name: "non JSON", credentials: "not json"},
		{name: "missing apiKey", credentials: `{"baseUrl":"https://example.test"}`},
		{name: "blank apiKey", credentials: `{"apiKey":"  "}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAbuseipdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "abuseipdb.check_ip",
				Input:       map[string]any{"ipAddress": "8.8.8.8"},
				Credentials: test.credentials,
			})
			assertAbuseipdbError(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
		})
	}
}

func TestAbuseipdbUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		body    string
		code    string
		http    int
		message string
	}{
		{
			name: "rate limited", status: http.StatusTooManyRequests,
			body: `{"errors":[{"detail":"Too many requests"}]}`,
			code: "rate_limited", http: http.StatusTooManyRequests, message: "Too many requests",
		},
		{
			name: "payment required quota", status: http.StatusPaymentRequired,
			body: `{"errors":[{"detail":"Your plan quota is exhausted"}]}`,
			code: "rate_limited", http: http.StatusTooManyRequests, message: "Your plan quota is exhausted",
		},
		{
			name: "payment required", status: http.StatusPaymentRequired,
			body: `{"errors":[{"detail":"Payment required"}]}`,
			code: "provider_error", http: http.StatusPaymentRequired, message: "Payment required",
		},
		{
			name: "unauthorized is a provider error", status: http.StatusUnauthorized,
			body: `{"message":"Invalid API key"}`,
			code: "provider_error", http: http.StatusBadGateway, message: "Invalid API key",
		},
		{
			name: "bad request", status: http.StatusBadRequest,
			body: `{"errors":[{"title":"Invalid ipAddress"}]}`,
			code: "provider_error", http: http.StatusBadRequest, message: "Invalid ipAddress",
		},
		{
			name: "server error", status: http.StatusInternalServerError,
			body: `{"errors":[{"detail":"Internal error"}]}`,
			code: "provider_error", http: http.StatusBadGateway, message: "Internal error",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAbuseipdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "abuseipdb.check_ip",
				Input:       map[string]any{"ipAddress": "8.8.8.8"},
				Credentials: abuseipdbTestCredentials,
			})
			assertAbuseipdbError(t, err, test.code, test.http)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && runtimeError.Message != test.message {
				t.Fatalf("message = %q, want %q", runtimeError.Message, test.message)
			}
		})
	}
}

func TestAbuseipdbMalformedResponses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		action string
		input  map[string]any
		body   string
	}{
		{
			name: "invalid JSON", action: "abuseipdb.check_ip",
			input: map[string]any{"ipAddress": "8.8.8.8"}, body: `not json`,
		},
		{
			name: "non object", action: "abuseipdb.check_ip",
			input: map[string]any{"ipAddress": "8.8.8.8"}, body: `[]`,
		},
		{
			name: "missing data", action: "abuseipdb.check_ip",
			input: map[string]any{"ipAddress": "8.8.8.8"}, body: `{}`,
		},
		{
			name: "missing integer field", action: "abuseipdb.check_ip",
			input: map[string]any{"ipAddress": "8.8.8.8"},
			body:  `{"data":{"ipAddress":"8.8.8.8","isPublic":true,"ipVersion":4,"abuseConfidenceScore":1,"numDistinctUsers":1}}`,
		},
		{
			name: "verbose reports not array", action: "abuseipdb.check_ip",
			input: map[string]any{"ipAddress": "8.8.8.8", "verbose": true},
			body: `{"data":{"ipAddress":"8.8.8.8","isPublic":true,"ipVersion":4,"abuseConfidenceScore":1,
				"totalReports":1,"numDistinctUsers":1,"hostnames":[],"reports":{}}}`,
		},
		{
			name: "reports results not array", action: "abuseipdb.get_reports",
			input: map[string]any{"ipAddress": "8.8.8.8"},
			body:  `{"data":{"results":{},"total":0,"page":1,"count":0,"perPage":25,"lastPage":1}}`,
		},
		{
			name: "block missing integer", action: "abuseipdb.check_block",
			input: map[string]any{"network": "1.2.3.0/24"},
			body: `{"data":{"networkAddress":"1.2.3.0","netmask":"255.255.255.0","minAddress":"1.2.3.1",
				"maxAddress":"1.2.3.254","addressSpaceDesc":"Example","reportedAddress":[]}}`,
		},
		{
			name: "blacklist data not array", action: "abuseipdb.blacklist",
			input: map[string]any{}, body: `{"meta":{"generatedAt":"2026-12-20"},"data":{}}`,
		},
		{
			name: "blacklist missing generatedAt", action: "abuseipdb.blacklist",
			input: map[string]any{}, body: `{"data":[]}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAbuseipdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       test.input,
				Credentials: abuseipdbTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
		})
	}
}
