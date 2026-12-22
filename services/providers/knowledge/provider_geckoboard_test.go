package knowledge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const geckoboardTestCredentials = `{"apiKey":"secret"}`

func newGeckoboardTestExecutor(t *testing.T, handler http.HandlerFunc) *GeckoboardExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &GeckoboardExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestGeckoboardActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		payload string
		check   func(t *testing.T, body map[string]any, out map[string]any)
	}{
		{
			name:    "find or create dataset",
			action:  "geckoboard.find_or_create_dataset",
			input:   map[string]any{"datasetId": "sales.by_day", "fields": map[string]any{"amount": map[string]any{"type": "number"}}, "uniqueBy": []any{"id"}},
			method:  http.MethodPut,
			path:    "/datasets/sales.by_day",
			payload: `{"id":"sales.by_day","fields":{"amount":{"type":"number"}},"unique_by":["id"]}`,
			check: func(t *testing.T, body map[string]any, out map[string]any) {
				if _, ok := body["unique_by"]; !ok {
					t.Errorf("body = %#v, want unique_by", body)
				}
				dataset := out["dataset"].(map[string]any)
				if dataset["id"] != "sales.by_day" {
					t.Errorf("dataset = %#v", dataset)
				}
				unique := dataset["unique_by"].([]string)
				if len(unique) != 1 || unique[0] != "id" {
					t.Errorf("unique_by = %#v", dataset["unique_by"])
				}
			},
		},
		{
			name:    "append dataset data",
			action:  "geckoboard.append_dataset_data",
			input:   map[string]any{"datasetId": "sales.by_day", "records": []any{map[string]any{"id": 1}}, "deleteBy": "date"},
			method:  http.MethodPost,
			path:    "/datasets/sales.by_day/data",
			payload: `{}`,
			check: func(t *testing.T, body map[string]any, out map[string]any) {
				if body["delete_by"] != "date" {
					t.Errorf("body = %#v", body)
				}
				if len(out) != 0 {
					t.Errorf("out = %#v, want empty", out)
				}
			},
		},
		{
			name:    "replace dataset data",
			action:  "geckoboard.replace_dataset_data",
			input:   map[string]any{"datasetId": "sales.by_day", "records": []any{map[string]any{"id": 1}}},
			method:  http.MethodPut,
			path:    "/datasets/sales.by_day/data",
			payload: `{"replaced":true}`,
			check: func(t *testing.T, body map[string]any, out map[string]any) {
				if _, ok := body["data"].([]any); !ok {
					t.Errorf("body = %#v", body)
				}
				if out["replaced"] != true {
					t.Errorf("out = %#v", out)
				}
			},
		},
		{
			name:    "delete dataset",
			action:  "geckoboard.delete_dataset",
			input:   map[string]any{"datasetId": "sales.by_day"},
			method:  http.MethodDelete,
			path:    "/datasets/sales.by_day",
			payload: ``,
			check: func(t *testing.T, body map[string]any, out map[string]any) {
				if len(out) != 0 {
					t.Errorf("out = %#v, want empty", out)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var request map[string]any
			executor := newGeckoboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				raw, _ := io.ReadAll(r.Body)
				if len(raw) > 0 {
					_ = json.Unmarshal(raw, &request)
				}
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: geckoboardTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			test.check(t, request, out.(map[string]any))
		})
	}
}

func TestGeckoboardInputValidation(t *testing.T) {
	t.Parallel()

	executor := newGeckoboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Geckoboard")
	})

	tests := []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing dataset id", "geckoboard.delete_dataset", map[string]any{}},
		{"fields not object", "geckoboard.find_or_create_dataset", map[string]any{"datasetId": "x", "fields": "nope"}},
		{"records not array", "geckoboard.append_dataset_data", map[string]any{"datasetId": "x", "records": "nope"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: geckoboardTestCredentials,
				Input:       test.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestGeckoboardUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"not found", http.StatusNotFound, "provider_error", http.StatusNotFound},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newGeckoboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"upstream failure"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "geckoboard.delete_dataset",
				Credentials: geckoboardTestCredentials,
				Input:       map[string]any{"datasetId": "x"},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestGeckoboardMalformedResponse(t *testing.T) {
	t.Parallel()

	executor := newGeckoboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"fields":{}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "geckoboard.find_or_create_dataset",
		Credentials: geckoboardTestCredentials,
		Input:       map[string]any{"datasetId": "x", "fields": map[string]any{}},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestGeckoboardCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newGeckoboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling Geckoboard")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "geckoboard.delete_dataset",
			Credentials: credentials,
			Input:       map[string]any{"datasetId": "x"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestGeckoboardUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newGeckoboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach Geckoboard")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "geckoboard.list_datasets",
		Credentials: geckoboardTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
