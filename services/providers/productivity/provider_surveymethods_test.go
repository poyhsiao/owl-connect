package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const surveymethodsTestCredentials = `{"apiKey":"sm-secret","loginId":"user@example.com"}`

func newSurveyMethodsTestExecutor(t *testing.T, handler http.HandlerFunc) *surveymethodsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSurveyMethodsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSurveyMethodsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		method   string
		response string
	}{
		{
			action: "surveymethods.get_account", wantPath: "/user@example.com/sm-secret/users/details/", method: http.MethodGet,
			response: `{"status":"ok","user":{"account_type":"Pro","member_since":"01/01/2020","expires_on":"01/01/2027","subscription_status":"active"}}`,
		},
		{
			action: "surveymethods.list_surveys", input: map[string]any{"recordsPerPage": 10, "startPage": 2},
			wantPath: "/user@example.com/sm-secret/surveys/details/10/2/", method: http.MethodGet,
			response: `{"status":"ok","rowcount":1,"pages":[{"number":2,"surveys":[{"code":"S1","title":"T","status":"open","created_date":"d","latest_launch_date":"","closed_date":"","web_launch_url":""}]}]}`,
		},
		{
			action: "surveymethods.get_survey", input: map[string]any{"surveyCode": "S1"},
			wantPath: "/user@example.com/sm-secret/surveys/S1/", method: http.MethodGet,
			response: `{"status":"ok","survey":{"code":"S1","title":"T","folder_name":"F","page_count":1,"question_count":2,"status":"open","ssl":{"survey_link":"l","published_reports":"r"},"anonymous":"no","attempts":"1","width":"600","collaborated":"no","created_date":"d","latest_launch_date":"","closed_date":"","web_launch_url":"u","default_publish_url":"p","response_count":3}}`,
		},
		{
			action: "surveymethods.list_email_lists", wantPath: "/user@example.com/sm-secret/emaillists/codes/", method: http.MethodGet,
			response: `{"status":"ok","rowcount":1,"email_lists":[{"code":"L1","name":"List","type":"Basic"}]}`,
		},
		{
			action: "surveymethods.create_email_list", input: map[string]any{"emailListType": "Basic", "emailListName": "List", "customFieldLabels": []any{"City"}},
			wantPath: "/user@example.com/sm-secret/emaillists/create/", method: http.MethodPost,
			response: `{"status":"ok","email_list":{"code":"L1","name":"List"}}`,
		},
		{
			action: "surveymethods.add_email_list_contact", input: map[string]any{"emailListCode": "L1", "email": "a@b.com"},
			wantPath: "/user@example.com/sm-secret/emaillists/L1/append/a@b.com/", method: http.MethodPost,
			response: `{"status":"ok"}`,
		},
		{
			action: "surveymethods.list_email_list_contacts", input: map[string]any{"emailListCode": "L1"},
			wantPath: "/user@example.com/sm-secret/emaillists/L1/", method: http.MethodGet,
			response: `{"status":"ok","rowcount":1,"list_type":"Basic","custom_field_labels":{"City":"city"},"email_list":[{"email":"a@b.com","custom_field_values":{"City":"NYC"}}]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSurveyMethodsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), tc.method, tc.wantPath)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: surveymethodsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestSurveyMethodsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSurveyMethodsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":"sm-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surveymethods.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surveymethods.get_survey", Credentials: surveymethodsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surveymethods.get_account", Credentials: surveymethodsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surveymethods.nope", Credentials: surveymethodsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
