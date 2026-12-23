package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bunnycdnTestCredentials = `{"apiKey":"test-key"}`

func newBunnycdnTestExecutor(t *testing.T, handler http.HandlerFunc) *bunnycdnExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBunnycdnExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBunnycdnListPullZones(t *testing.T) {
	t.Parallel()

	var method, path, query, accessKey string
	executor := newBunnycdnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, accessKey = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("AccessKey")
		_, _ = w.Write([]byte(`{"Items":[{"Id":1,"Name":"alpha","CertificateKey":"secret"}],"CurrentPage":2,"TotalItems":3,"HasMoreItems":true}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bunnycdn.list_pull_zones",
		Input:       map[string]any{"page": float64(2), "perPage": float64(10), "search": "alpha", "includeCertificate": true},
		Credentials: bunnycdnTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_pull_zones: %v", err)
	}
	if method != http.MethodGet || path != "/pullzone" {
		t.Fatalf("request = %s %s", method, path)
	}
	if accessKey != "test-key" {
		t.Fatalf("AccessKey = %q", accessKey)
	}
	for _, fragment := range []string{"page=2", "perPage=10", "search=alpha", "includeCertificate=true"} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("query %q missing %q", query, fragment)
		}
	}

	payload := out.(map[string]any)
	zones := payload["pullZones"].([]any)
	zone := zones[0].(map[string]any)
	if _, ok := zone["CertificateKey"]; ok {
		t.Fatalf("CertificateKey was not stripped: %#v", zone)
	}
	if payload["currentPage"] != 2 || payload["totalItems"] != 3 || payload["hasMoreItems"] != true {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestBunnycdnGetPullZone(t *testing.T) {
	t.Parallel()

	var path string
	executor := newBunnycdnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"Id":7,"Name":"alpha","Hostnames":[{"Id":1,"CertificateKey":"secret"}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bunnycdn.get_pull_zone",
		Input:       map[string]any{"pullZoneId": float64(7)},
		Credentials: bunnycdnTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_pull_zone: %v", err)
	}
	if path != "/pullzone/7" {
		t.Fatalf("path = %q", path)
	}
	zone := out.(map[string]any)["pullZone"].(map[string]any)
	hostname := zone["Hostnames"].([]any)[0].(map[string]any)
	if _, ok := hostname["CertificateKey"]; ok {
		t.Fatalf("CertificateKey was not stripped: %#v", hostname)
	}
}

func TestBunnycdnPurgePullZoneCache(t *testing.T) {
	t.Parallel()

	var method, path string
	var body map[string]any
	executor := newBunnycdnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusNoContent)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bunnycdn.purge_pull_zone_cache",
		Input:       map[string]any{"pullZoneId": float64(7), "cacheTag": "home"},
		Credentials: bunnycdnTestCredentials,
	})
	if err != nil {
		t.Fatalf("purge_pull_zone_cache: %v", err)
	}
	if method != http.MethodPost || path != "/pullzone/7/purgeCache" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["CacheTag"] != "home" {
		t.Fatalf("body = %#v", body)
	}
	payload := out.(map[string]any)
	if payload["pullZoneId"] != 7 || payload["purged"] != true || payload["cacheTag"] != "home" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestBunnycdnInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBunnycdnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, input := range []map[string]any{
		{},
		{"pullZoneId": float64(0)},
		{"pullZoneId": "7"},
		{"pullZoneId": float64(7), "perPage": float64(2)},
	} {
		action := "bunnycdn.get_pull_zone"
		if _, ok := input["perPage"]; ok {
			action = "bunnycdn.list_pull_zones"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: bunnycdnTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBunnycdnUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newBunnycdnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"Message":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bunnycdn.get_pull_zone",
		Input:       map[string]any{"pullZoneId": float64(7)},
		Credentials: bunnycdnTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBunnycdnCredentialError(t *testing.T) {
	t.Parallel()

	executor := newBunnycdnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bunnycdn.list_pull_zones"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
