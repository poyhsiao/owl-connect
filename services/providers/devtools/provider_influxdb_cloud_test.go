package devtools

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const influxdbCloudCredentials = `{"apiKey":"influx-secret","apiBaseUrl":"https://us-east-1-1.aws.cloud2.influxdata.com"}`

func newInfluxDBCloudTestExecutor(t *testing.T, handler http.HandlerFunc) *influxDBCloudExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewInfluxDBCloudExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestInfluxDBCloudActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotMethod, gotQuery, gotBody string
	executor := newInfluxDBCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotMethod, gotQuery = r.Header.Get("authorization"), r.Method, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		switch {
		case r.URL.Path == "/api/v2/buckets":
			_, _ = io.WriteString(w, `{"buckets":[{"id":"b1"}],"links":{"next":"/next"}}`)
		case r.URL.Path == "/api/v2/buckets/b1":
			_, _ = io.WriteString(w, `{"id":"b1","name":"metrics"}`)
		case r.URL.Path == "/query":
			_, _ = io.WriteString(w, `{"results":[{"statement_id":0}]}`)
		case r.URL.Path == "/write":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	buckets, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "influxdb_cloud.list_buckets", Input: map[string]any{"limit": float64(5)}, Credentials: influxdbCloudCredentials,
	})
	if err != nil || gotAuth != "Token influx-secret" || gotQuery != "limit=5" {
		t.Fatalf("list_buckets = %#v, auth=%q query=%q, %v", buckets, gotAuth, gotQuery, err)
	}
	if len(buckets.(map[string]any)["buckets"].([]any)) != 1 {
		t.Fatalf("buckets = %#v", buckets)
	}
	bucket, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "influxdb_cloud.get_bucket", Input: map[string]any{"bucketId": "b1"}, Credentials: influxdbCloudCredentials,
	})
	if err != nil || bucket.(map[string]any)["bucket"].(map[string]any)["name"] != "metrics" {
		t.Fatalf("get_bucket = %#v, %v", bucket, err)
	}
	query, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "influxdb_cloud.query_influxql",
		Input:       map[string]any{"database": "metrics", "query": "SELECT * FROM cpu", "epoch": "ms"},
		Credentials: influxdbCloudCredentials,
	})
	if err != nil || gotQuery != "db=metrics&epoch=ms&q=SELECT+*+FROM+cpu" || len(query.(map[string]any)["results"].([]any)) != 1 {
		t.Fatalf("query_influxql = %#v, query=%q, %v", query, gotQuery, err)
	}
	written, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "influxdb_cloud.write_line_protocol",
		Input:       map[string]any{"database": "metrics", "lineProtocol": "cpu,host=a value=1", "precision": "s"},
		Credentials: influxdbCloudCredentials,
	})
	if err != nil || gotMethod != http.MethodPost || gotBody != "cpu,host=a value=1" || written.(map[string]any)["written"] != true {
		t.Fatalf("write_line_protocol = %#v, %s %q, %v", written, gotMethod, gotBody, err)
	}
	partial, err := newInfluxDBCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"error":"partial write"}`)
	}).Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "influxdb_cloud.write_line_protocol",
		Input:       map[string]any{"database": "metrics", "lineProtocol": "cpu value=1"},
		Credentials: influxdbCloudCredentials,
	})
	if err != nil || partial.(map[string]any)["partial"] != true {
		t.Fatalf("partial write = %#v, %v", partial, err)
	}
}

func TestInfluxDBCloudInputValidation(t *testing.T) {
	t.Parallel()
	executor := newInfluxDBCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name        string
		action      string
		input       map[string]any
		credentials string
	}{
		{"missing bucketId", "influxdb_cloud.get_bucket", map[string]any{}, influxdbCloudCredentials},
		{"missing database", "influxdb_cloud.query_influxql", map[string]any{"query": "SELECT 1"}, influxdbCloudCredentials},
		{"bad epoch", "influxdb_cloud.query_influxql", map[string]any{"database": "m", "query": "SELECT 1", "epoch": "day"}, influxdbCloudCredentials},
		{"missing lineProtocol", "influxdb_cloud.write_line_protocol", map[string]any{"database": "m"}, influxdbCloudCredentials},
		{"bad precision", "influxdb_cloud.write_line_protocol", map[string]any{"database": "m", "lineProtocol": "x", "precision": "day"}, influxdbCloudCredentials},
		{"limit too high", "influxdb_cloud.list_buckets", map[string]any{"limit": float64(101)}, influxdbCloudCredentials},
		{"missing base url", "influxdb_cloud.list_buckets", map[string]any{}, `{"apiKey":"influx-secret"}`},
		{"disallowed base url", "influxdb_cloud.list_buckets", map[string]any{}, `{"apiKey":"influx-secret","apiBaseUrl":"https://evil.example.com"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: test.credentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestInfluxDBCloudCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := newInfluxDBCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" ","apiBaseUrl":"https://us-east-1-1.aws.cloud2.influxdata.com"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "influxdb_cloud.list_buckets", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow influx-secret"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad influx-secret"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newInfluxDBCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "influxdb_cloud.list_buckets", Input: map[string]any{}, Credentials: influxdbCloudCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "influx-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestInfluxDBCloudUnknownAction(t *testing.T) {
	t.Parallel()
	_, err := NewInfluxDBCloudExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "influxdb_cloud.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
