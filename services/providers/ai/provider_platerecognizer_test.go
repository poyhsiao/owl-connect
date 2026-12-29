package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const platerecognizerTestCredentials = `{"apiKey":"plate-secret"}`

func newPlaterecognizerTestExecutor(t *testing.T, handler http.HandlerFunc) *platerecognizerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlaterecognizerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlaterecognizerActions(t *testing.T) {
	t.Parallel()

	t.Run("read_number_plates", func(t *testing.T) {
		t.Parallel()
		var body, auth string
		executor := newPlaterecognizerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			bodyBytes, _ := io.ReadAll(r.Body)
			body, auth = string(bodyBytes), r.Header.Get("Authorization")
			if r.Method != http.MethodPost || r.URL.Path != "/v1/plate-reader/" {
				t.Errorf("%s %s", r.Method, r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"processing_time":42.5,"filename":"car.png","camera_id":null,"timestamp":null,"results":[{"box":{"xmin":1},"plate":"ABC123","region":{"code":"US","score":0.9},"score":0.95,"dscore":0.9}]}`)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "platerecognizer.read_number_plates",
			Input: map[string]any{
				"uploadUrl": "https://example.com/car.png",
				"regions":   []any{"US-CA"},
				"mmc":       true,
				"direction": true,
				"config":    map[string]any{"regions": []any{"us"}},
			},
			Credentials: platerecognizerTestCredentials,
		})
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		if auth != "Token plate-secret" {
			t.Fatalf("auth = %q", auth)
		}
		for _, want := range []string{`name="upload_url"`, "https://example.com/car.png", `name="regions"`, "US-CA", `name="mmc"`, "true", `name="direction"`, `name="config"`, `{"regions":["us"]}`} {
			if !strings.Contains(body, want) {
				t.Fatalf("body %q missing %q", body, want)
			}
		}
		result := out.(map[string]any)
		if result["processingTime"].(float64) != 42.5 || len(result["results"].([]any)) != 1 {
			t.Fatalf("output = %#v", result)
		}
	})

	t.Run("get_statistics", func(t *testing.T) {
		t.Parallel()
		executor := newPlaterecognizerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/v1/statistics/" {
				t.Errorf("%s %s", r.Method, r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"usage":{"month":12,"calls":100,"year":2026,"resets_on":"2027-01-01"},"total_calls":1000}`)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "platerecognizer.get_statistics", Credentials: platerecognizerTestCredentials,
		})
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		if out.(map[string]any)["totalCalls"].(int) != 1000 {
			t.Fatalf("output = %#v", out)
		}
	})
}

func TestPlaterecognizerValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPlaterecognizerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"plate-secret rejected"}`)
	})

	for _, input := range []map[string]any{
		{},
		{"uploadUrl": "https://example.com/car.png", "uploadBase64": "AAAA"},
		{"uploadUrl": "https://example.com/car.png", "direction": true},
		{"uploadUrl": "https://example.com/car.png", "config": map[string]any{"detection_mode": "vehicle"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "platerecognizer.read_number_plates", Input: input, Credentials: platerecognizerTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "platerecognizer.unknown", Credentials: platerecognizerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad-json", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "platerecognizer.get_statistics", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "platerecognizer.get_statistics", Credentials: platerecognizerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "plate-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPlaterecognizerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"quota reached"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "platerecognizer.get_statistics", Credentials: platerecognizerTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
