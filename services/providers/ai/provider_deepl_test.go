package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const deeplTestCredentials = `{"apiKey":"secret"}`

func newDeepLTestExecutor(t *testing.T, handler http.HandlerFunc) *DeepLExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DeepLExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDeepLListSupportedLanguages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		input      map[string]any
		path       string
		wantType   string
		wantQuery  string
		wantFormal bool
		payload    string
	}{
		{
			name:     "source",
			path:     "/v2/languages",
			wantType: "source",
			payload:  `[{"language":"EN","name":"English"}]`,
		},
		{
			name:       "target",
			input:      map[string]any{"type": "target"},
			path:       "/v2/languages",
			wantType:   "target",
			wantQuery:  "type=target",
			wantFormal: true,
			payload:    `[{"language":"DE","name":"German","supports_formality":true},{"language":"EN","name":"English"}]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDeepLTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.URL.RawQuery; got != test.wantQuery {
					t.Errorf("query = %q, want %q", got, test.wantQuery)
				}
				if got := r.Header.Get("Authorization"); got != "DeepL-Auth-Key secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "deepl.list_supported_languages",
				Credentials: deeplTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("list_supported_languages: %v", err)
			}
			record := out.(map[string]any)
			if record["type"] != test.wantType {
				t.Errorf("type = %#v", record["type"])
			}
			languages := record["languages"].([]any)
			first := languages[0].(map[string]any)
			if _, ok := first["supports_formality"]; ok != test.wantFormal {
				t.Errorf("supports_formality present = %v, want %v", ok, test.wantFormal)
			}
			if test.wantFormal && test.name == "target" {
				if second := languages[1].(map[string]any); second["supports_formality"] != false {
					t.Errorf("default supports_formality = %#v", second["supports_formality"])
				}
			}
		})
	}
}

func TestDeepLGetUsage(t *testing.T) {
	t.Parallel()

	executor := newDeepLTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/usage" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"character_count":100,"character_limit":500,"document_count":2,"start_time":"2026-01-01T00:00:00Z","end_time":"not a date","products":[{"product_type":"translate","character_count":90}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "deepl.get_usage",
		Credentials: deeplTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_usage: %v", err)
	}
	usage := out.(map[string]any)["usage"].(map[string]any)
	if usage["character_count"] != 100 || usage["character_limit"] != 500 || usage["document_count"] != 2 {
		t.Errorf("usage = %#v", usage)
	}
	if usage["start_time"] != "2026-01-01T00:00:00Z" {
		t.Errorf("start_time = %#v", usage["start_time"])
	}
	if _, ok := usage["end_time"]; ok {
		t.Errorf("end_time = %#v, want it omitted", usage["end_time"])
	}
	products := usage["products"].([]any)
	if len(products) != 1 || products[0].(map[string]any)["product_type"] != "translate" {
		t.Errorf("products = %#v", products)
	}
}

func TestDeepLTranslateText(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newDeepLTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/translate" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"translations":[{"detected_source_language":"EN","text":"Hallo","billed_characters":5}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "deepl.translate_text",
		Credentials: deeplTestCredentials,
		Input: map[string]any{
			"texts":                  []any{"hello", "world"},
			"target_lang":            "DE",
			"source_lang":            "EN",
			"context":                "greeting",
			"formality":              "more",
			"split_sentences":        "1",
			"preserve_formatting":    true,
			"show_billed_characters": false,
		},
	})
	if err != nil {
		t.Fatalf("translate_text: %v", err)
	}

	if texts := request["text"].([]any); len(texts) != 2 || texts[0] != "hello" {
		t.Errorf("text = %#v", request["text"])
	}
	for key, want := range map[string]any{
		"target_lang": "DE", "source_lang": "EN", "context": "greeting", "formality": "more",
		"split_sentences": "1", "preserve_formatting": true, "show_billed_characters": false,
	} {
		if request[key] != want {
			t.Errorf("request %s = %#v, want %#v", key, request[key], want)
		}
	}

	translations := out.(map[string]any)["translations"].([]any)
	translation := translations[0].(map[string]any)
	if translation["text"] != "Hallo" || translation["billed_characters"] != 5 || translation["detected_source_language"] != "EN" {
		t.Errorf("translation = %#v", translation)
	}
	if _, ok := translation["model_type_used"]; ok {
		t.Errorf("model_type_used = %#v, want it omitted", translation["model_type_used"])
	}
}

func TestDeepLErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		wantCode   string
		wantStatus int
	}{
		{http.StatusBadRequest, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusUnauthorized, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusForbidden, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusNotFound, "provider_error", http.StatusBadGateway},
		{http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{456, "rate_limited", http.StatusTooManyRequests},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newDeepLTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "deepl.get_usage",
				Credentials: deeplTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestDeepLInvalidResponses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		payload string
	}{
		{"languages not array", "deepl.list_supported_languages", `{}`},
		{"language missing name", "deepl.list_supported_languages", `[{"language":"EN"}]`},
		{"usage not object", "deepl.get_usage", `[]`},
		{"usage missing limit", "deepl.get_usage", `{"character_count":1}`},
		{"translations missing array", "deepl.translate_text", `{"translations":null}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDeepLTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: deeplTestCredentials,
				Input:       map[string]any{"texts": []any{"hello"}, "target_lang": "DE"},
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestDeepLInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newDeepLTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	for _, input := range []map[string]any{
		{},
		{"texts": []any{}, "target_lang": "DE"},
		{"texts": []any{"  "}, "target_lang": "DE"},
		{"texts": []any{"hello"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "deepl.translate_text",
			Credentials: deeplTestCredentials,
			Input:       input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "deepl.get_usage",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDeepLUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newDeepLTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "deepl.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
