package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func genderizeTestExecutor(t *testing.T, handler http.HandlerFunc) *genderizeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGenderizeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func genderizeExecute(executor *genderizeExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestGenderizeExecutorPredictGender(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := genderizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"name":"peter","gender":"male","probability":0.99,"count":123,"country_id":"US"}`)
	})

	out, err := genderizeExecute(executor, "genderize.predict_gender", map[string]any{"name": "peter", "country_id": "US"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("apikey") != "secret" || lastQuery.Get("name") != "peter" || lastQuery.Get("country_id") != "US" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["gender"] != "male" || result["probability"] != 0.99 || result["count"] != 123 || result["country_id"] != "US" {
		t.Fatalf("result = %#v", result)
	}
}

func TestGenderizeExecutorPredictGenderWithoutCountry(t *testing.T) {
	t.Parallel()
	executor := genderizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("country_id") {
			t.Errorf("unexpected country_id: %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"name":"alex","gender":null,"probability":0.5,"count":2}`)
	})

	out, err := genderizeExecute(executor, "genderize.predict_gender", map[string]any{"name": "alex"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["gender"] != nil {
		t.Fatalf("gender = %#v, want nil", result["gender"])
	}
	if _, ok := result["country_id"]; ok {
		t.Fatalf("country_id = %#v, want omitted", result["country_id"])
	}
}

func TestGenderizeExecutorBatch(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := genderizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `[{"name":"a","gender":"female","probability":0.7,"count":1},{"name":"b","gender":"male","probability":0.6,"count":2}]`)
	})

	out, err := genderizeExecute(executor, "genderize.predict_gender_batch", map[string]any{"names": []any{"a", "b"}}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got := lastQuery["name[]"]; len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("name[] = %v", got)
	}
	result, _ := out.(map[string]any)
	predictions, ok := result["predictions"].([]any)
	if !ok || len(predictions) != 2 {
		t.Fatalf("predictions = %#v", result["predictions"])
	}
}

func TestGenderizeExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := genderizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"name": ""}, {"name": 42}} {
		_, err := genderizeExecute(executor, "genderize.predict_gender", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	eleven := make([]any, 11)
	for index := range eleven {
		eleven[index] = "name"
	}
	for _, input := range []map[string]any{
		{},
		{"names": []any{}},
		{"names": []any{"ok", ""}},
		{"names": eleven},
		{"names": "a"},
	} {
		_, err := genderizeExecute(executor, "genderize.predict_gender_batch", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "genderize.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestGenderizeExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"payment required", http.StatusPaymentRequired, `{"error":"upgrade"}`, "rate_limited"},
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{"invalid input", http.StatusUnprocessableEntity, `{"error":"bad name"}`, "invalid_input"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{"error":"boom"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := genderizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := genderizeExecute(executor, "genderize.predict_gender", map[string]any{"name": "peter"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestGenderizeExecutorNormalizationErrors(t *testing.T) {
	t.Parallel()
	bodies := map[string]string{
		"non-json":           `not json`,
		"empty":              ``,
		"missing name":       `{"gender":"male","probability":0.5,"count":1}`,
		"missing prob":       `{"name":"a","gender":"male","count":1}`,
		"non-integer count":  `{"name":"a","gender":"male","probability":0.5,"count":1.5}`,
		"unsupported gender": `{"name":"a","gender":"other","probability":0.5,"count":1}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := genderizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			_, err := genderizeExecute(executor, "genderize.predict_gender", map[string]any{"name": "peter"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}

	shortBatch := genderizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[{"name":"a","gender":"male","probability":0.5,"count":1}]`)
	})
	_, err := genderizeExecute(shortBatch, "genderize.predict_gender_batch", map[string]any{"names": []any{"a", "b"}}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	arrayForSingle := genderizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})
	_, err = genderizeExecute(arrayForSingle, "genderize.predict_gender", map[string]any{"name": "peter"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestGenderizeExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := genderizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := genderizeExecute(executor, "genderize.predict_gender", map[string]any{"name": "peter"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
