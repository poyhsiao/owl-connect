package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const datascopeTestCredentials = `{"apiKey":"datascope-secret"}`

func newDatascopeTestExecutor(t *testing.T, handler http.HandlerFunc) *datascopeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDatascopeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/"

	return executor
}

func TestDatascopeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            map[string]string
		wantLocation         string
		response             string
		wantField            string
		wantAnswers          []any
	}{
		{
			"datascope.list_answers", http.MethodGet, "v2/answers",
			map[string]any{"formId": float64(3), "limit": float64(10)}, map[string]string{"form_id": "3", "limit": "10"}, "",
			`[{"form_id":3,"form_answer_id":9,"code":"Q1","answer":"yes"}]`, "answers",
			[]any{map[string]any{
				"formId": float64(3), "formAnswerId": float64(9), "formCode": "Q1",
				"answers": map[string]any{"answer": "yes"},
			}},
		},
		{
			"datascope.list_answers_with_full_metadata", http.MethodGet, "answers",
			map[string]any{"formId": float64(3)}, map[string]string{"form_id": "3"}, "",
			`[{"form_id":3,"form_answer_id":9,"answers":[{"question_id":1,"question_value":"ok"}]}]`, "answers",
			[]any{map[string]any{
				"formId": float64(3), "formAnswerId": float64(9),
				"questions": []any{map[string]any{"questionId": float64(1), "questionValue": "ok"}},
			}},
		},
		{"datascope.list_locations", http.MethodGet, "locations", nil, nil, "", `[{"id":1,"name":"NY"}]`, "locations", nil},
		{"datascope.create_location", http.MethodPost, "locations", map[string]any{"code": "NY", "name": "New York"}, nil, "New York", `{"id":1,"name":"New York"}`, "location", nil},
		{"datascope.update_location", http.MethodPost, "locations/1", map[string]any{"locationId": float64(1), "name": "NYC"}, nil, "NYC", `{"id":1,"name":"NYC"}`, "location", nil},
		{"datascope.list_list_elements", http.MethodGet, "metadata_objects", map[string]any{"metadataType": "regions"}, map[string]string{"metadata_type": "regions"}, "", `[{"id":1,"name":"North"}]`, "elements", nil},
		{"datascope.get_list_element", http.MethodGet, "metadata_object", map[string]any{"metadataType": "regions", "elementId": float64(1)}, map[string]string{"metadata_type": "regions", "metadata_id": "1"}, "", `{"id":1,"name":"North"}`, "element", nil},
		{"datascope.create_list_element", http.MethodPost, "metadata_object", map[string]any{"metadataType": "regions", "code": "N", "name": "North"}, map[string]string{"metadata_type": "regions"}, "", `{"id":1,"name":"North"}`, "element", nil},
		{"datascope.update_list_element", http.MethodPost, "metadata_object/1", map[string]any{"elementId": float64(1), "name": "North2"}, nil, "", `{"id":1,"name":"North2"}`, "element", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newDatascopeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: datascopeTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != "/"+tc.path || gotAuth != "datascope-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			if tc.wantLocation != "" {
				location, _ := gotBody["location"].(map[string]any)
				if location == nil || location["name"] != tc.wantLocation {
					t.Errorf("body = %#v", gotBody)
				}
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("payload = %#v", out)
			}
			if tc.wantAnswers != nil && !reflect.DeepEqual(payload["answers"], tc.wantAnswers) {
				t.Errorf("%s answers = %#v, want %#v", tc.action, payload["answers"], tc.wantAnswers)
			}
		})
	}
}

func TestDatascopeFilterValidation(t *testing.T) {
	t.Parallel()

	executor := newDatascopeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid filter should not reach upstream")
	})
	for _, input := range []map[string]any{
		{"formId": "bad"},
		{"limit": "bad"},
		{"offset": 1.5},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "datascope.list_answers", Input: input, Credentials: datascopeTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
}

func TestDatascopeFormCodeFallback(t *testing.T) {
	t.Parallel()

	executor := newDatascopeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[{"form_id":3,"form_answer_id":9,"code":""},{"form_id":3,"form_answer_id":10,"code":"Q2"}]`)
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "datascope.list_answers", Credentials: datascopeTestCredentials,
	})
	if err != nil {
		t.Fatal(err)
	}
	answers := out.(map[string]any)["answers"].([]any)
	if _, present := answers[0].(map[string]any)["formCode"]; present {
		t.Errorf("blank code should not produce formCode: %#v", answers[0])
	}
	if got := answers[1].(map[string]any)["formCode"]; got != "Q2" {
		t.Errorf("formCode = %#v, want Q2", got)
	}
}

func TestDatascopeErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newDatascopeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad datascope-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "datascope.update_location", Input: map[string]any{"locationId": -1}, Credentials: datascopeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "datascope.list_list_elements", Credentials: datascopeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "datascope.list_locations", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "datascope.unknown", Credentials: datascopeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "datascope.list_locations", Credentials: datascopeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "datascope-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
