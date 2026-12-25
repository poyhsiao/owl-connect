package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const buildiumTestCredentials = `{"apiKey":"buildium-secret","clientId":"buildium-client"}`

func newBuildiumTestExecutor(t *testing.T, handler http.HandlerFunc) *buildiumExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBuildiumExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func buildiumExecute(executor *buildiumExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBuildiumActions(t *testing.T) {
	t.Parallel()

	var method, path, clientID, clientSecret string
	var query url.Values
	response := `{}`
	executor := newBuildiumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.Query()
		clientID, clientSecret = r.Header.Get("x-buildium-client-id"), r.Header.Get("x-buildium-client-secret")
		_, _ = io.WriteString(w, response)
	})

	response = `{"Items":[{"Id":1},{"Id":2}],"Count":2}`
	out, err := buildiumExecute(executor, "buildium.list_properties", map[string]any{
		"limit":       float64(10),
		"offset":      float64(5),
		"orderBy":     "Id desc",
		"propertyIds": []any{float64(1), float64(2)},
	}, buildiumTestCredentials)
	if err != nil {
		t.Fatalf("list_properties: %v", err)
	}
	if method != http.MethodGet || path != "/v1/rentals" || clientID != "buildium-client" || clientSecret != "buildium-secret" {
		t.Fatalf("request = %s %s id=%s secret=%s", method, path, clientID, clientSecret)
	}
	for key, want := range map[string]string{"limit": "10", "offset": "5", "orderby": "Id desc", "propertyids": "1,2"} {
		if got := query.Get(key); got != want {
			t.Fatalf("query[%s] = %q, want %q", key, got, want)
		}
	}
	if out.(map[string]any)["count"] != 2 || len(out.(map[string]any)["items"].([]any)) != 2 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"Id":7,"Name":"Sunset"}`
	out, err = buildiumExecute(executor, "buildium.get_property", map[string]any{"propertyId": float64(7)}, buildiumTestCredentials)
	if err != nil || path != "/v1/rentals/7" {
		t.Fatalf("get_property: path=%s err=%v", path, err)
	}
	if out.(map[string]any)["property"].(map[string]any)["Id"] != float64(7) {
		t.Fatalf("get_property out = %#v", out)
	}

	response = `[{"Id":1}]`
	if _, err := buildiumExecute(executor, "buildium.list_units", map[string]any{"unitIds": []any{float64(3)}}, buildiumTestCredentials); err != nil {
		t.Fatalf("list_units: %v", err)
	}
	if path != "/v1/rentals/units" || query.Get("unitids") != "3" {
		t.Fatalf("list_units = %s %v", path, query)
	}

	response = `{"Id":9}`
	if _, err := buildiumExecute(executor, "buildium.get_unit", map[string]any{"unitId": float64(9)}, buildiumTestCredentials); err != nil || path != "/v1/rentals/units/9" {
		t.Fatalf("get_unit: path=%s err=%v", path, err)
	}

	response = `{"Items":[],"Count":0}`
	if _, err := buildiumExecute(executor, "buildium.list_owners", map[string]any{"rentalOwnerIds": []any{float64(4)}}, buildiumTestCredentials); err != nil {
		t.Fatalf("list_owners: %v", err)
	}
	if path != "/v1/rentals/owners" || query.Get("rentalownerids") != "4" {
		t.Fatalf("list_owners = %s %v", path, query)
	}

	response = `{"Id":5}`
	if _, err := buildiumExecute(executor, "buildium.get_owner", map[string]any{"rentalOwnerId": float64(5)}, buildiumTestCredentials); err != nil || path != "/v1/rentals/owners/5" {
		t.Fatalf("get_owner: path=%s err=%v", path, err)
	}

	response = `[{"Id":1}]`
	if _, err := buildiumExecute(executor, "buildium.list_property_notes", map[string]any{
		"propertyId":          float64(7),
		"updatedDateTimeFrom": "2026-01-01",
		"updatedDateTimeTo":   "2026-02-01",
		"lastUpdatedByUserId": float64(3),
		"orderBy":             "Id",
	}, buildiumTestCredentials); err != nil {
		t.Fatalf("list_property_notes: %v", err)
	}
	if path != "/v1/rentals/7/notes" {
		t.Fatalf("list_property_notes path = %s", path)
	}
	for key, want := range map[string]string{
		"updateddatetimefrom": "2026-01-01",
		"updateddatetimeto":   "2026-02-01",
		"lastupdatedbyuserid": "3",
		"orderby":             "Id",
	} {
		if got := query.Get(key); got != want {
			t.Fatalf("query[%s] = %q, want %q", key, got, want)
		}
	}
}

func TestBuildiumInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBuildiumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, input := range []map[string]any{{}, {"propertyId": float64(0)}, {"propertyId": float64(-1)}, {"propertyId": float64(1.5)}, {"propertyId": "1"}} {
		_, err := buildiumExecute(executor, "buildium.get_property", input, buildiumTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := buildiumExecute(executor, "buildium.list_properties", map[string]any{"limit": "10"}, buildiumTestCredentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = buildiumExecute(executor, "buildium.unknown", nil, buildiumTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBuildiumUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"server error", http.StatusInternalServerError, `oops`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{"Message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"Message":"bad key"}`, "provider_error"},
		{"not found", http.StatusNotFound, `{"Message":"missing"}`, "invalid_input"},
		{"unprocessable", http.StatusUnprocessableEntity, `{"Message":"bad"}`, "invalid_input"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBuildiumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := buildiumExecute(executor, "buildium.list_properties", nil, buildiumTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestBuildiumInvalidPayload(t *testing.T) {
	t.Parallel()

	for _, body := range []string{`"text"`} {
		executor := newBuildiumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})
		_, err := buildiumExecute(executor, "buildium.list_properties", nil, buildiumTestCredentials)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestBuildiumCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBuildiumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "  ", "not json", `{"apiKey":"  ","clientId":"c"}`, `{"apiKey":"k"}`} {
		_, err := buildiumExecute(executor, "buildium.list_properties", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBuildiumQueryIdentity(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := newBuildiumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `[]`)
	})
	identity, err := executor.QueryIdentity(context.Background(), buildiumTestCredentials)
	if err != nil || identity != "buildium-client" {
		t.Fatalf("identity = %q, err = %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), buildiumTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestBuildiumUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()

	executor := newBuildiumTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"Message":"invalid buildium-secret"}`)
	})
	_, err := buildiumExecute(executor, "buildium.list_properties", nil, buildiumTestCredentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if strings.Contains(err.Error(), "buildium-secret") {
		t.Fatalf("upstream error leaked client secret: %v", err)
	}
}

func TestBuildiumProxyOverridesClientIDHeader(t *testing.T) {
	t.Parallel()

	var clientIDs []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		clientIDs = r.Header.Values("x-buildium-client-id")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewBuildiumProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	_, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Path:        "/v1/rentals/properties",
		Credentials: buildiumTestCredentials,
		Headers: map[string][]string{
			"X-Buildium-Client-Id":   {"attacker-client"},
			" x-buildium-client-id ": {"attacker-client-2"},
		},
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if len(clientIDs) != 1 || clientIDs[0] != "buildium-client" {
		t.Fatalf("client id headers = %v", clientIDs)
	}
}
