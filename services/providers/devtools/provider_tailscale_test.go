package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

type tailscaleActionCase struct {
	action  string
	input   map[string]any
	method  string
	path    string
	query   string
	body    string
	ifMatch string
	scope   string
}

func TestTailscaleActions(t *testing.T) {
	t.Parallel()
	type recordedRequest struct {
		method, path, query, body                                    string
		authorization, contentType, ifMatch, scope, tokenContentType string
	}
	var last recordedRequest
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			last.tokenContentType = r.Header.Get("Content-Type")
			if err := r.ParseForm(); err != nil {
				t.Errorf("token form: %v", err)
			}
			last.scope = r.PostForm.Get("scope")
			if r.Method != http.MethodPost || r.PostForm.Get("grant_type") != "client_credentials" ||
				r.PostForm.Get("client_id") != "cid" || r.PostForm.Get("client_secret") != "csecret" {
				t.Errorf("token request = %s %v", r.Method, r.PostForm)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = io.WriteString(w, `{"access_token":"ts-token","token_type":"Bearer"}`)
			return
		}
		last.method = r.Method
		last.path = r.URL.Path
		last.query = r.URL.RawQuery
		last.authorization = r.Header.Get("Authorization")
		last.contentType = r.Header.Get("Content-Type")
		last.ifMatch = r.Header.Get("If-Match")
		raw, _ := io.ReadAll(r.Body)
		last.body = string(raw)
		w.Header().Set("content-type", "application/json")
		w.Header().Set("ETag", "etag-1")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	executor := &tailscaleExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"clientId":"cid","clientSecret":"csecret"}`

	for _, tc := range tailscaleActionCases {
		t.Run(tc.action, func(t *testing.T) {
			last = recordedRequest{}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Input: tc.input, Credentials: credentials})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if last.method != tc.method {
				t.Fatalf("method = %q, want %q", last.method, tc.method)
			}
			if last.path != tc.path {
				t.Fatalf("path = %q, want %q", last.path, tc.path)
			}
			if last.query != tc.query {
				t.Fatalf("query = %q, want %q", last.query, tc.query)
			}
			if last.authorization != "Bearer ts-token" {
				t.Fatalf("authorization = %q", last.authorization)
			}
			if last.ifMatch != tc.ifMatch {
				t.Fatalf("If-Match = %q, want %q", last.ifMatch, tc.ifMatch)
			}
			if last.scope != tc.scope {
				t.Fatalf("token scope = %q, want %q", last.scope, tc.scope)
			}
			if last.tokenContentType != "application/x-www-form-urlencoded" {
				t.Fatalf("token content-type = %q", last.tokenContentType)
			}
			if tc.body == "" {
				if last.body != "" {
					t.Fatalf("body = %q, want none", last.body)
				}
			} else {
				if last.contentType != "application/json" {
					t.Fatalf("content-type = %q", last.contentType)
				}
				var want, got any
				if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
					t.Fatalf("expected body %q: %v", tc.body, err)
				}
				if err := json.Unmarshal([]byte(last.body), &got); err != nil {
					t.Fatalf("body %q: %v", last.body, err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("body = %#v, want %#v", got, want)
				}
			}
			want := any(map[string]any{"ok": true})
			if tc.action == "tailscale.get_policy_file" {
				want = map[string]any{"policy": map[string]any{"ok": true}, "etag": "etag-1"}
			}
			if !reflect.DeepEqual(out, want) {
				t.Fatalf("out = %#v, want %#v", out, want)
			}
		})
	}
}

func TestTailscaleCredentialTailnet(t *testing.T) {
	t.Parallel()
	var path string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			_, _ = io.WriteString(w, `{"access_token":"ts-token","token_type":"Bearer"}`)
			return
		}
		path = r.URL.Path
		_, _ = io.WriteString(w, `{}`)
	})
	executor := &tailscaleExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"clientId":"cid","clientSecret":"csecret","tailnet":"example.com"}`

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tailscale.list_devices", Input: map[string]any{}, Credentials: credentials}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if path != "/tailnet/example.com/devices" {
		t.Fatalf("path = %q", path)
	}
	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil {
		t.Fatalf("QueryIdentity: %v", err)
	}
	if identity != "tailscale:example.com" {
		t.Fatalf("identity = %q", identity)
	}
}

func TestTailscaleEmptyResponseIsNull(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			_, _ = io.WriteString(w, `{"access_token":"ts-token","token_type":"Bearer"}`)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	executor := &tailscaleExecutor{client: server.Client(), baseURL: server.URL}

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "tailscale.delete_device",
		Input:       map[string]any{"deviceId": "d1"},
		Credentials: `{"clientId":"cid","clientSecret":"csecret"}`,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out != nil {
		t.Fatalf("out = %#v, want nil", out)
	}
}

func TestTailscaleErrorMapping(t *testing.T) {
	t.Parallel()
	apiStatus := http.StatusOK
	apiBody := `{"ok":true}`
	tokenStatus := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if tokenStatus != http.StatusOK {
				w.WriteHeader(tokenStatus)
				_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"bad client"}`)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"ts-token","token_type":"Bearer"}`)
			return
		}
		if apiStatus != http.StatusOK {
			w.WriteHeader(apiStatus)
		}
		_, _ = io.WriteString(w, apiBody)
	})
	executor := &tailscaleExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"clientId":"cid","clientSecret":"csecret"}`
	cases := []struct {
		name       string
		status     int
		body       string
		code       string
		httpStatus int
		message    string
	}{
		{"bad request", http.StatusBadRequest, `{"message":"bad request"}`, "provider_error", http.StatusBadRequest, "bad request"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"unauthorized"}`, "provider_error", http.StatusBadGateway, "unauthorized"},
		{"forbidden", http.StatusForbidden, `{"message":"forbidden"}`, "provider_error", http.StatusBadGateway, "forbidden"},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests, "slow down"},
		{"server error", http.StatusInternalServerError, `{"error":"boom"}`, "provider_error", http.StatusBadGateway, "boom"},
		{"invalid json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway, "Tailscale returned an invalid JSON response."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			apiStatus, apiBody = tc.status, tc.body
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tailscale.list_devices", Input: map[string]any{}, Credentials: credentials})
			providertest.AssertRuntimeCode(t, err, tc.code)
			var runtimeError *contract.RuntimeError
			if !errors.As(err, &runtimeError) {
				t.Fatalf("error = %v", err)
			}
			if runtimeError.Status != tc.httpStatus {
				t.Fatalf("status = %d, want %d", runtimeError.Status, tc.httpStatus)
			}
			if !strings.Contains(runtimeError.Message, tc.message) {
				t.Fatalf("message = %q, want %q", runtimeError.Message, tc.message)
			}
		})
	}

	apiStatus, apiBody = http.StatusOK, `{"ok":true}`
	tokenStatus = http.StatusUnauthorized
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tailscale.list_devices", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	tokenStatus = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tailscale.list_devices", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestTailscaleInputValidation(t *testing.T) {
	t.Parallel()
	executor := &tailscaleExecutor{client: http.DefaultClient, baseURL: "https://api.tailscale.com/api/v2"}
	credentials := `{"clientId":"cid","clientSecret":"csecret"}`
	cases := []struct {
		name string
		req  contract.ExecuteRequest
		code string
	}{
		{"unknown action", contract.ExecuteRequest{ActionID: "tailscale.nope", Credentials: credentials}, "action_not_found"},
		{"missing credential", contract.ExecuteRequest{ActionID: "tailscale.list_devices"}, "connection_credential_invalid"},
		{"bad credential json", contract.ExecuteRequest{ActionID: "tailscale.list_devices", Credentials: "nope"}, "connection_credential_invalid"},
		{"missing client id", contract.ExecuteRequest{ActionID: "tailscale.list_devices", Credentials: `{"clientSecret":"s"}`}, "connection_credential_invalid"},
		{"missing path parameter", contract.ExecuteRequest{ActionID: "tailscale.get_device", Input: map[string]any{}, Credentials: credentials}, "invalid_input"},
		{"missing body field", contract.ExecuteRequest{ActionID: "tailscale.set_device_routes", Input: map[string]any{"deviceId": "d1"}, Credentials: credentials}, "invalid_input"},
		{"wrong body field type", contract.ExecuteRequest{ActionID: "tailscale.set_device_routes", Input: map[string]any{"deviceId": "d1", "routes": "x"}, Credentials: credentials}, "invalid_input"},
		{"wrong boolean type", contract.ExecuteRequest{ActionID: "tailscale.set_device_authorized", Input: map[string]any{"deviceId": "d1", "authorized": "yes"}, Credentials: credentials}, "invalid_input"},
		{"wrong text type", contract.ExecuteRequest{ActionID: "tailscale.set_device_name", Input: map[string]any{"deviceId": "d1", "name": float64(1)}, Credentials: credentials}, "invalid_input"},
		{"wrong object type", contract.ExecuteRequest{ActionID: "tailscale.update_split_dns", Input: map[string]any{"splitDns": "x"}, Credentials: credentials}, "invalid_input"},
		{"bad enum", contract.ExecuteRequest{ActionID: "tailscale.get_log_streaming_status", Input: map[string]any{"logType": "other"}, Credentials: credentials}, "invalid_input"},
		{"repeated query not array", contract.ExecuteRequest{ActionID: "tailscale.list_configuration_audit_logs", Input: map[string]any{"start": "a", "end": "b", "actors": "x"}, Credentials: credentials}, "invalid_input"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), tc.req)
			providertest.AssertRuntimeCode(t, err, tc.code)
		})
	}
}

var tailscaleActionCases = []tailscaleActionCase{
	{
		action: "tailscale.list_devices",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/devices",
		scope:  "devices:core:read",
	},
	{
		action: "tailscale.get_device",
		input:  map[string]any{"deviceId": "deviceId-1"},
		method: http.MethodGet,
		path:   "/device/deviceId-1",
		scope:  "devices:core:read",
	},
	{
		action: "tailscale.list_device_routes",
		input:  map[string]any{"deviceId": "deviceId-1"},
		method: http.MethodGet,
		path:   "/device/deviceId-1/routes",
		scope:  "devices:routes:read",
	},
	{
		action: "tailscale.get_device_posture_attributes",
		input:  map[string]any{"deviceId": "deviceId-1"},
		method: http.MethodGet,
		path:   "/device/deviceId-1/attributes",
		scope:  "devices:posture_attributes:read",
	},
	{
		action: "tailscale.list_configuration_audit_logs",
		input:  map[string]any{"start": "v-start", "end": "v-end", "actors": []any{"qa", "qb"}, "targets": []any{"qa", "qb"}, "events": []any{"qa", "qb"}},
		method: http.MethodGet,
		path:   "/tailnet/-/logging/configuration",
		query:  "actor=qa&actor=qb&end=v-end&event=qa&event=qb&start=v-start&target=qa&target=qb",
		scope:  "logs:configuration:read",
	},
	{
		action: "tailscale.get_log_streaming_status",
		input:  map[string]any{"logType": "configuration"},
		method: http.MethodGet,
		path:   "/tailnet/-/logging/configuration/stream/status",
		scope:  "log_streaming:read",
	},
	{
		action: "tailscale.list_dns_nameservers",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/dns/nameservers",
		scope:  "dns:read",
	},
	{
		action: "tailscale.get_dns_preferences",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/dns/preferences",
		scope:  "dns:read",
	},
	{
		action: "tailscale.list_dns_search_paths",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/dns/searchpaths",
		scope:  "dns:read",
	},
	{
		action: "tailscale.get_split_dns",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/dns/split-dns",
		scope:  "dns:read",
	},
	{
		action: "tailscale.get_dns_configuration",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/dns/configuration",
		scope:  "dns:read",
	},
	{
		action: "tailscale.list_users",
		input:  map[string]any{"role": "owner"},
		method: http.MethodGet,
		path:   "/tailnet/-/users",
		query:  "role=owner&type=all",
		scope:  "users:read",
	},
	{
		action: "tailscale.get_user",
		input:  map[string]any{"userId": "userId-1"},
		method: http.MethodGet,
		path:   "/users/userId-1",
		scope:  "users:read",
	},
	{
		action: "tailscale.get_contacts",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/contacts",
		scope:  "account_settings:read",
	},
	{
		action: "tailscale.get_tailnet_settings",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/settings",
		scope:  "",
	},
	{
		action: "tailscale.list_services",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/services",
		scope:  "services:read",
	},
	{
		action: "tailscale.get_service",
		input:  map[string]any{"serviceName": "serviceName-1"},
		method: http.MethodGet,
		path:   "/tailnet/-/services/serviceName-1",
		scope:  "services:read",
	},
	{
		action: "tailscale.set_device_routes",
		input:  map[string]any{"deviceId": "deviceId-1", "routes": []any{"a", "b"}},
		method: http.MethodPost,
		path:   "/device/deviceId-1/routes",
		body:   "{\"routes\":[\"a\",\"b\"]}",
		scope:  "devices:routes",
	},
	{
		action: "tailscale.set_device_authorized",
		input:  map[string]any{"deviceId": "deviceId-1", "authorized": true},
		method: http.MethodPost,
		path:   "/device/deviceId-1/authorized",
		body:   "{\"authorized\":true}",
		scope:  "devices:core",
	},
	{
		action: "tailscale.set_device_name",
		input:  map[string]any{"deviceId": "deviceId-1", "name": "v-name"},
		method: http.MethodPost,
		path:   "/device/deviceId-1/name",
		body:   "{\"name\":\"v-name\"}",
		scope:  "devices:core",
	},
	{
		action: "tailscale.set_device_tags",
		input:  map[string]any{"deviceId": "deviceId-1", "tags": []any{"a", "b"}},
		method: http.MethodPost,
		path:   "/device/deviceId-1/tags",
		body:   "{\"tags\":[\"a\",\"b\"]}",
		scope:  "devices:core",
	},
	{
		action: "tailscale.set_device_ip",
		input:  map[string]any{"deviceId": "deviceId-1", "ipv4": "v-ipv4"},
		method: http.MethodPost,
		path:   "/device/deviceId-1/ip",
		body:   "{\"ipv4\":\"v-ipv4\"}",
		scope:  "devices:core",
	},
	{
		action: "tailscale.set_device_posture_attribute",
		input:  map[string]any{"deviceId": "deviceId-1", "attributeKey": "attributeKey-1", "value": "x", "expiry": "v-expiry", "comment": "v-comment"},
		method: http.MethodPost,
		path:   "/device/deviceId-1/attributes/attributeKey-1",
		body:   "{\"value\":\"x\",\"expiry\":\"v-expiry\",\"comment\":\"v-comment\"}",
		scope:  "devices:posture_attributes",
	},
	{
		action: "tailscale.set_dns_nameservers",
		input:  map[string]any{"dns": []any{"a", "b"}},
		method: http.MethodPost,
		path:   "/tailnet/-/dns/nameservers",
		body:   "{\"dns\":[\"a\",\"b\"]}",
		scope:  "dns",
	},
	{
		action: "tailscale.set_dns_preferences",
		input:  map[string]any{"magicDNS": true},
		method: http.MethodPost,
		path:   "/tailnet/-/dns/preferences",
		body:   "{\"magicDNS\":true}",
		scope:  "dns",
	},
	{
		action: "tailscale.set_dns_search_paths",
		input:  map[string]any{"searchPaths": []any{"a", "b"}},
		method: http.MethodPost,
		path:   "/tailnet/-/dns/searchpaths",
		body:   "{\"searchPaths\":[\"a\",\"b\"]}",
		scope:  "dns",
	},
	{
		action: "tailscale.update_split_dns",
		input:  map[string]any{"splitDns": map[string]any{"example.com": []any{"1.1.1.1"}}},
		method: http.MethodPatch,
		path:   "/tailnet/-/dns/split-dns",
		body:   "{\"example.com\":[\"1.1.1.1\"]}",
		scope:  "dns",
	},
	{
		action: "tailscale.set_split_dns",
		input:  map[string]any{"splitDns": map[string]any{"example.com": []any{"1.1.1.1"}}},
		method: http.MethodPut,
		path:   "/tailnet/-/dns/split-dns",
		body:   "{\"example.com\":[\"1.1.1.1\"]}",
		scope:  "dns",
	},
	{
		action: "tailscale.set_dns_configuration",
		input:  map[string]any{"configuration": map[string]any{"nameservers": []any{"1.1.1.1"}}},
		method: http.MethodPost,
		path:   "/tailnet/-/dns/configuration",
		body:   "{\"nameservers\":[\"1.1.1.1\"]}",
		scope:  "dns",
	},
	{
		action: "tailscale.update_tailnet_settings",
		input:  map[string]any{"settings": map[string]any{"magicDNS": true}},
		method: http.MethodPatch,
		path:   "/tailnet/-/settings",
		body:   "{\"magicDNS\":true}",
		scope:  "feature_settings",
	},
	{
		action: "tailscale.update_service",
		input:  map[string]any{"serviceName": "serviceName-1", "service": map[string]any{"ports": []any{"443"}}},
		method: http.MethodPut,
		path:   "/tailnet/-/services/serviceName-1",
		body:   "{\"ports\":[\"443\"]}",
		scope:  "services",
	},
	{
		action: "tailscale.list_service_hosts",
		input:  map[string]any{"serviceName": "serviceName-1"},
		method: http.MethodGet,
		path:   "/tailnet/-/services/serviceName-1/devices",
		scope:  "services devices:core",
	},
	{
		action: "tailscale.get_service_device_approval",
		input:  map[string]any{"serviceName": "serviceName-1", "deviceId": "deviceId-1"},
		method: http.MethodGet,
		path:   "/tailnet/-/services/serviceName-1/device/deviceId-1/approved",
		scope:  "services devices:core",
	},
	{
		action: "tailscale.update_service_device_approval",
		input:  map[string]any{"serviceName": "serviceName-1", "deviceId": "deviceId-1", "approved": true},
		method: http.MethodPost,
		path:   "/tailnet/-/services/serviceName-1/device/deviceId-1/approved",
		body:   "{\"approved\":true}",
		scope:  "services devices:core",
	},
	{
		action: "tailscale.batch_update_device_posture_attributes",
		input:  map[string]any{"nodes": map[string]any{"n1": map[string]any{"custom:x": nil}}, "comment": "v-comment"},
		method: http.MethodPatch,
		path:   "/tailnet/-/device-attributes",
		body:   "{\"nodes\":{\"n1\":{\"custom:x\":null}},\"comment\":\"v-comment\"}",
		scope:  "devices:posture_attributes",
	},
	{
		action: "tailscale.delete_device",
		input:  map[string]any{"deviceId": "deviceId-1"},
		method: http.MethodDelete,
		path:   "/device/deviceId-1",
		scope:  "devices:core",
	},
	{
		action: "tailscale.expire_device_key",
		input:  map[string]any{"deviceId": "deviceId-1"},
		method: http.MethodPost,
		path:   "/device/deviceId-1/expire",
		scope:  "devices:core",
	},
	{
		action: "tailscale.set_device_key_expiry",
		input:  map[string]any{"deviceId": "deviceId-1", "keyExpiryDisabled": true},
		method: http.MethodPost,
		path:   "/device/deviceId-1/key",
		body:   "{\"keyExpiryDisabled\":true}",
		scope:  "devices:core",
	},
	{
		action: "tailscale.delete_device_posture_attribute",
		input:  map[string]any{"deviceId": "deviceId-1", "attributeKey": "attributeKey-1"},
		method: http.MethodDelete,
		path:   "/device/deviceId-1/attributes/attributeKey-1",
		scope:  "devices:posture_attributes",
	},
	{
		action: "tailscale.get_log_streaming_configuration",
		input:  map[string]any{"logType": "configuration"},
		method: http.MethodGet,
		path:   "/tailnet/-/logging/configuration/stream",
		scope:  "log_streaming:read",
	},
	{
		action: "tailscale.set_log_streaming_configuration",
		input:  map[string]any{"logType": "configuration", "configuration": map[string]any{"destinationType": "s3"}},
		method: http.MethodPut,
		path:   "/tailnet/-/logging/configuration/stream",
		body:   "{\"destinationType\":\"s3\"}",
		scope:  "log_streaming",
	},
	{
		action: "tailscale.disable_log_streaming",
		input:  map[string]any{"logType": "configuration"},
		method: http.MethodDelete,
		path:   "/tailnet/-/logging/configuration/stream",
		scope:  "log_streaming",
	},
	{
		action: "tailscale.get_aws_external_id",
		input:  map[string]any{"reusable": true},
		method: http.MethodPost,
		path:   "/tailnet/-/aws-external-id",
		body:   "{\"reusable\":true}",
		scope:  "log_streaming",
	},
	{
		action: "tailscale.validate_aws_external_id",
		input:  map[string]any{"externalId": "externalId-1", "roleArn": "v-roleArn"},
		method: http.MethodPost,
		path:   "/tailnet/-/aws-external-id/externalId-1/validate-aws-trust-policy",
		body:   "{\"roleArn\":\"v-roleArn\"}",
		scope:  "log_streaming",
	},
	{
		action: "tailscale.list_keys",
		input:  map[string]any{"all": true},
		method: http.MethodGet,
		path:   "/tailnet/-/keys",
		query:  "all=true",
		scope:  "",
	},
	{
		action: "tailscale.create_key",
		input:  map[string]any{"key": map[string]any{"keyType": "auth"}},
		method: http.MethodPost,
		path:   "/tailnet/-/keys",
		body:   "{\"keyType\":\"auth\"}",
		scope:  "auth_keys",
	},
	{
		action: "tailscale.get_key",
		input:  map[string]any{"keyId": "keyId-1"},
		method: http.MethodGet,
		path:   "/tailnet/-/keys/keyId-1",
		scope:  "",
	},
	{
		action: "tailscale.delete_key",
		input:  map[string]any{"keyId": "keyId-1"},
		method: http.MethodDelete,
		path:   "/tailnet/-/keys/keyId-1",
		scope:  "",
	},
	{
		action: "tailscale.update_key",
		input:  map[string]any{"keyId": "keyId-1", "key": map[string]any{"keyType": "auth"}},
		method: http.MethodPut,
		path:   "/tailnet/-/keys/keyId-1",
		body:   "{\"keyType\":\"auth\"}",
		scope:  "",
	},
	{
		action: "tailscale.get_policy_file",
		input:  map[string]any{"details": true},
		method: http.MethodGet,
		path:   "/tailnet/-/acl",
		query:  "details=true",
		scope:  "policy_file:read",
	},
	{
		action:  "tailscale.set_policy_file",
		input:   map[string]any{"policy": map[string]any{"acls": []any{}}, "ifMatch": "etag-1"},
		method:  http.MethodPost,
		path:    "/tailnet/-/acl",
		body:    "{\"acls\":[]}",
		ifMatch: "etag-1",
		scope:   "policy_file",
	},
	{
		action: "tailscale.update_user_role",
		input:  map[string]any{"userId": "userId-1", "role": "v-role"},
		method: http.MethodPost,
		path:   "/users/userId-1/role",
		body:   "{\"role\":\"v-role\"}",
		scope:  "users",
	},
	{
		action: "tailscale.approve_user",
		input:  map[string]any{"userId": "userId-1"},
		method: http.MethodPost,
		path:   "/users/userId-1/approve",
		scope:  "users",
	},
	{
		action: "tailscale.suspend_user",
		input:  map[string]any{"userId": "userId-1"},
		method: http.MethodPost,
		path:   "/users/userId-1/suspend",
		scope:  "users",
	},
	{
		action: "tailscale.restore_user",
		input:  map[string]any{"userId": "userId-1"},
		method: http.MethodPost,
		path:   "/users/userId-1/restore",
		scope:  "users",
	},
	{
		action: "tailscale.delete_user",
		input:  map[string]any{"userId": "userId-1"},
		method: http.MethodPost,
		path:   "/users/userId-1/delete",
		scope:  "users",
	},
	{
		action: "tailscale.update_contact",
		input:  map[string]any{"contactType": "account", "email": "v-email"},
		method: http.MethodPatch,
		path:   "/tailnet/-/contacts/account",
		body:   "{\"email\":\"v-email\"}",
		scope:  "account_settings",
	},
	{
		action: "tailscale.resend_contact_verification_email",
		input:  map[string]any{"contactType": "account"},
		method: http.MethodPost,
		path:   "/tailnet/-/contacts/account/resend-verification-email",
		scope:  "account_settings",
	},
	{
		action: "tailscale.list_webhooks",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/webhooks",
		scope:  "webhooks:read",
	},
	{
		action: "tailscale.create_webhook",
		input:  map[string]any{"webhook": map[string]any{"events": []any{"nodeCreated"}}},
		method: http.MethodPost,
		path:   "/tailnet/-/webhooks",
		body:   "{\"events\":[\"nodeCreated\"]}",
		scope:  "webhooks",
	},
	{
		action: "tailscale.get_webhook",
		input:  map[string]any{"endpointId": "endpointId-1"},
		method: http.MethodGet,
		path:   "/webhooks/endpointId-1",
		scope:  "webhooks:read",
	},
	{
		action: "tailscale.update_webhook",
		input:  map[string]any{"endpointId": "endpointId-1", "webhook": map[string]any{"events": []any{"nodeCreated"}}},
		method: http.MethodPatch,
		path:   "/webhooks/endpointId-1",
		body:   "{\"events\":[\"nodeCreated\"]}",
		scope:  "webhooks",
	},
	{
		action: "tailscale.delete_webhook",
		input:  map[string]any{"endpointId": "endpointId-1"},
		method: http.MethodDelete,
		path:   "/webhooks/endpointId-1",
		scope:  "webhooks",
	},
	{
		action: "tailscale.test_webhook",
		input:  map[string]any{"endpointId": "endpointId-1"},
		method: http.MethodPost,
		path:   "/webhooks/endpointId-1/test",
		scope:  "webhooks",
	},
	{
		action: "tailscale.rotate_webhook_secret",
		input:  map[string]any{"endpointId": "endpointId-1"},
		method: http.MethodPost,
		path:   "/webhooks/endpointId-1/rotate",
		scope:  "webhooks",
	},
	{
		action: "tailscale.delete_service",
		input:  map[string]any{"serviceName": "serviceName-1"},
		method: http.MethodDelete,
		path:   "/tailnet/-/services/serviceName-1",
		scope:  "services",
	},
	{
		action: "tailscale.list_oauth_apps",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/oauth-apps",
		scope:  "oauth_apps:read",
	},
	{
		action: "tailscale.create_oauth_app",
		input:  map[string]any{"app": map[string]any{"name": "app"}},
		method: http.MethodPost,
		path:   "/tailnet/-/oauth-apps",
		body:   "{\"name\":\"app\"}",
		scope:  "oauth_apps",
	},
	{
		action: "tailscale.get_oauth_app",
		input:  map[string]any{"appId": "appId-1"},
		method: http.MethodGet,
		path:   "/tailnet/-/oauth-apps/appId-1",
		scope:  "oauth_apps:read",
	},
	{
		action: "tailscale.update_oauth_app",
		input:  map[string]any{"appId": "appId-1", "app": map[string]any{"name": "app"}},
		method: http.MethodPut,
		path:   "/tailnet/-/oauth-apps/appId-1",
		body:   "{\"name\":\"app\"}",
		scope:  "oauth_apps",
	},
	{
		action: "tailscale.delete_oauth_app",
		input:  map[string]any{"appId": "appId-1"},
		method: http.MethodDelete,
		path:   "/tailnet/-/oauth-apps/appId-1",
		scope:  "oauth_apps",
	},
	{
		action: "tailscale.list_device_invites",
		input:  map[string]any{"deviceId": "deviceId-1"},
		method: http.MethodGet,
		path:   "/device/deviceId-1/device-invites",
		scope:  "device_invites:read",
	},
	{
		action: "tailscale.get_device_invite",
		input:  map[string]any{"deviceInviteId": "deviceInviteId-1"},
		method: http.MethodGet,
		path:   "/device-invites/deviceInviteId-1",
		scope:  "device_invites:read",
	},
	{
		action: "tailscale.delete_device_invite",
		input:  map[string]any{"deviceInviteId": "deviceInviteId-1"},
		method: http.MethodDelete,
		path:   "/device-invites/deviceInviteId-1",
		scope:  "device_invites",
	},
	{
		action: "tailscale.list_network_flow_logs",
		input:  map[string]any{"start": "v-start", "end": "v-end"},
		method: http.MethodGet,
		path:   "/tailnet/-/logging/network",
		query:  "end=v-end&start=v-start",
		scope:  "logs:network:read",
	},
	{
		action: "tailscale.preview_policy_rule_matches",
		input:  map[string]any{"type": "user", "previewFor": "v-previewFor", "policy": map[string]any{"acls": []any{}}},
		method: http.MethodPost,
		path:   "/tailnet/-/acl/preview",
		query:  "previewFor=v-previewFor&type=user",
		body:   "{\"acls\":[]}",
		scope:  "policy_file:read",
	},
	{
		action: "tailscale.validate_policy_file",
		input:  map[string]any{"validation": map[string]any{"acls": []any{}}},
		method: http.MethodPost,
		path:   "/tailnet/-/acl/validate",
		body:   "{\"acls\":[]}",
		scope:  "policy_file:read",
	},
	{
		action: "tailscale.list_posture_integrations",
		input:  map[string]any{},
		method: http.MethodGet,
		path:   "/tailnet/-/posture/integrations",
		scope:  "feature_settings:read",
	},
	{
		action: "tailscale.create_posture_integration",
		input:  map[string]any{"integration": map[string]any{"provider": "falcon"}},
		method: http.MethodPost,
		path:   "/tailnet/-/posture/integrations",
		body:   "{\"provider\":\"falcon\"}",
		scope:  "feature_settings",
	},
	{
		action: "tailscale.get_posture_integration",
		input:  map[string]any{"integrationId": "integrationId-1"},
		method: http.MethodGet,
		path:   "/posture/integrations/integrationId-1",
		scope:  "feature_settings:read",
	},
	{
		action: "tailscale.update_posture_integration",
		input:  map[string]any{"integrationId": "integrationId-1", "integration": map[string]any{"provider": "falcon"}},
		method: http.MethodPatch,
		path:   "/posture/integrations/integrationId-1",
		body:   "{\"provider\":\"falcon\"}",
		scope:  "feature_settings",
	},
	{
		action: "tailscale.delete_posture_integration",
		input:  map[string]any{"integrationId": "integrationId-1"},
		method: http.MethodDelete,
		path:   "/posture/integrations/integrationId-1",
		scope:  "feature_settings",
	},
}
