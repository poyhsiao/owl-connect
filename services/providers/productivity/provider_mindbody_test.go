package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mindbodyTestCredentials = `{"apiKey":"test-key"}`

func newMindbodyTestExecutor(t *testing.T, handler http.HandlerFunc) *mindbodyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMindbodyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMindbodyListBusinesses(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotQuery url.Values
	executor := newMindbodyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery = r.Header.Get("API-Key"), r.URL.Query()
		if r.URL.Path != "/partnergateway/consumer/activity/v1/businesses" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"pageCount":2,"businesses":[
			{"id":1,"name":"Studio","locations":[{"id":10,"city":"Taipei"}],"extra":true},
			{"id":2,"name":"Gym"}
		]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mindbody.list_businesses",
		Input:       map[string]any{"pageNumber": float64(2), "businessIds": []any{"a", "b"}},
		Credentials: mindbodyTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_businesses: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("API-Key = %q", gotKey)
	}
	if gotQuery.Get("pageNumber") != "2" {
		t.Fatalf("pageNumber = %q", gotQuery.Get("pageNumber"))
	}
	if ids := gotQuery["businessIds"]; len(ids) != 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("businessIds = %#v", ids)
	}
	payload := out.(map[string]any)
	if payload["pageCount"] != float64(2) {
		t.Fatalf("pageCount = %#v", payload["pageCount"])
	}
	businesses := payload["businesses"].([]any)
	first := businesses[0].(map[string]any)
	if first["name"] != "Studio" || first["extra"] != true {
		t.Fatalf("first business = %#v", first)
	}
	if locations := first["locations"].([]any); len(locations) != 1 {
		t.Fatalf("locations = %#v", locations)
	}
	second := businesses[1].(map[string]any)
	if locations, ok := second["locations"].([]any); !ok || len(locations) != 0 {
		t.Fatalf("second locations = %#v", second["locations"])
	}
}

func TestMindbodyMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"not an object", `[]`},
		{"no businesses", `{"pageCount":1}`},
		{"business not object", `{"businesses":[1]}`},
		{"location not object", `{"businesses":[{"locations":[1]}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newMindbodyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "mindbody.list_businesses",
				Credentials: mindbodyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestMindbodyUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", 502},
		{"not found", http.StatusNotFound, `{"title":"no business"}`, "invalid_input", 422},
		{"bad request", http.StatusBadRequest, `{"errors":[{"detail":"bad page"}]}`, "invalid_input", 422},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newMindbodyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "mindbody.list_businesses",
				Credentials: mindbodyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestMindbodyInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMindbodyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mindbody.list_businesses", Input: map[string]any{"pageNumber": 1.5}, Credentials: mindbodyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "mindbody.list_businesses", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestMindbodyUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewMindbodyExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mindbody.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
