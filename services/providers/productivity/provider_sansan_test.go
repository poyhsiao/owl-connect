package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const sansanTestCredentials = `{"apiKey":"sansan-secret"}`

func newSansanTestExecutor(t *testing.T, handler http.HandlerFunc, store *[]byte) *sansanExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSansanExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL+"/v6.0"
	if store != nil {
		executor.upload = func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, _ string) (*models.FileRecord, error) {
			*store = body
			return &models.FileRecord{ID: 19, Filename: filename, Size: int64(len(body))}, nil
		}
	}
	return executor
}

func TestSansanActions(t *testing.T) {
	t.Parallel()

	var stored []byte
	executor := newSansanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Sansan-Api-Key"); got != "sansan-secret" {
			t.Errorf("X-Sansan-Api-Key = %s", got)
		}
		switch r.URL.Path {
		case "/v6.0/me":
			_, _ = w.Write([]byte(`{"id":"u1","name":"Ada"}`))
		case "/v6.0/bizCards", "/v6.0/tags", "/v6.0/admin/departments", "/v6.0/admin/accessControl/pattern":
			_, _ = w.Write([]byte(`{"data":[{"id":"1"}],"hasMore":true,"nextPageToken":"next-1"}`))
		case "/v6.0/reports":
			if r.Method == http.MethodGet {
				if r.URL.Query().Get("type[]") != "meeting" {
					t.Errorf("reports query = %s", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"1"}],"hasMore":true,"nextPageToken":"next-1"}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"created"}`))
			}
		case "/v6.0/bizCards/b1", "/v6.0/persons/p1":
			_, _ = w.Write([]byte(`{"id":"b1"}`))
		case "/v6.0/bizCards/b1/tags":
			_, _ = w.Write([]byte(`{"data":[],"hasMore":false}`))
		case "/v6.0/admin/accessControl/department/d1/pattern":
			if r.Method == http.MethodPut {
				_, _ = w.Write([]byte(`{"aclPatternId":"p1"}`))
			} else {
				_, _ = w.Write([]byte(`{"aclPatternId":"p1"}`))
			}
		case "/v6.0/admin/accessControl/pattern/p1":
			if r.Method != http.MethodPut && r.Method != http.MethodDelete {
				t.Errorf("pattern method = %s", r.Method)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/v6.0/organizationSettings/emailClient":
			if r.Method == http.MethodPut {
				_, _ = w.Write([]byte(`{"emailClient":"outlook"}`))
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		case "/v6.0/admin/import/reports", "/v6.0/bizCards/images", "/v6.0/admin/import/bizCards/images":
			_, _ = w.Write([]byte(`{"id":"created"}`))
		case "/v6.0/bizCards/b1/image":
			if r.URL.Query().Get("side") != "back" {
				t.Errorf("side = %s", r.URL.Query().Get("side"))
			}
			_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xe0})
		case "/v6.0/organization/users", "/v6.0/organization/departments":
			_, _ = w.Write([]byte("TempId,UserId\n1,2\r\n"))
		case "/v6.0/organization/check":
			w.WriteHeader(http.StatusNoContent)
		case "/v6.0/organization/jobs":
			_, _ = w.Write([]byte(`{"importId":"job-1"}`))
		case "/v6.0/organization/jobs/job-1":
			_, _ = w.Write([]byte(`{"importStatus":2}`))
		case "/v6.0/organization/jobs/job-1/result":
			_, _ = w.Write([]byte("result-csv"))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}, &stored)

	call := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: sansanTestCredentials, Input: input,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out.(map[string]any)
	}

	if out := call("sansan.get_current_user", nil); out["name"] != "Ada" {
		t.Fatalf("get_current_user = %#v", out)
	}
	if out := call("sansan.list_business_cards", map[string]any{"updatedFrom": "2026-01-01T00:00:00+09:00", "updatedTo": "2026-02-01T00:00:00+09:00"}); out["nextPageToken"] != "next-1" {
		t.Fatalf("list_business_cards = %#v", out)
	}
	call("sansan.get_business_card", map[string]any{"businessCardId": "b1", "includeTags": true})
	call("sansan.list_business_card_tags", map[string]any{"businessCardId": "b1"})
	call("sansan.list_contact_reports", map[string]any{"type": []any{"meeting"}})
	call("sansan.list_departments", nil)
	call("sansan.get_department_access_control", map[string]any{"departmentId": "d1"})
	call("sansan.set_department_access_control", map[string]any{"departmentId": "d1", "aclPatternId": "p1"})
	call("sansan.create_access_control_pattern", map[string]any{"aclPatternName": "n", "details": []any{map[string]any{"objectDepartmentId": "d1", "accessibleFieldsSettingsName": "s"}}})
	call("sansan.update_access_control_pattern", map[string]any{"patternId": "p1", "aclPatternName": "n2"})
	call("sansan.delete_access_control_pattern", map[string]any{"patternId": "p1"})
	if out := call("sansan.get_default_email_client", nil); out["settings"] != nil {
		t.Fatalf("get_default_email_client = %#v", out)
	}
	call("sansan.set_default_email_client", map[string]any{"emailClient": "outlook"})
	call("sansan.create_business_card", map[string]any{"companyName": "Acme"})
	call("sansan.create_contact_report", map[string]any{
		"startTime": "2026-01-01T10:00:00+09:00", "endTime": "2026-01-01T11:00:00+09:00",
		"externalAttendees": []any{"a@example.com"}, "type": "meeting",
	})
	if out := call("sansan.get_business_card_image", map[string]any{"businessCardId": "b1", "side": "back"}); out["fileId"] != "19" {
		t.Fatalf("get_business_card_image = %#v", out)
	}
	call("sansan.export_organization_users", map[string]any{"delimiter": "comma"})
	if string(stored) != "TempId,UserId\n1,2\r\n" {
		t.Fatalf("exported csv = %q", stored)
	}
	call("sansan.export_organization_departments", nil)
	if out := call("sansan.check_organization_import", nil); out["valid"] != true {
		t.Fatalf("check_organization_import = %#v", out)
	}
	if out := call("sansan.submit_organization_import", map[string]any{"delimiter": "comma", "users": []any{map[string]any{"UserId": "u1"}}}); out["importId"] != "job-1" {
		t.Fatalf("submit_organization_import = %#v", out)
	}
	if out := call("sansan.get_organization_import_status", map[string]any{"importId": "job-1"}); out["status"] != "completed" {
		t.Fatalf("get_organization_import_status = %#v", out)
	}
	if out := call("sansan.get_organization_import_result", map[string]any{"importId": "job-1"}); out["report"] == nil {
		t.Fatalf("get_organization_import_result = %#v", out)
	}
}

func TestSansanValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSansanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad sansan-secret","error":[{"Code":"invalid_api_key"}]}`))
	}, nil)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sansan.get_current_user", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sansan.get_business_card", Credentials: sansanTestCredentials, Input: map[string]any{"businessCardId": "."},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sansan.create_business_card", Credentials: sansanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sansan.create_contact_report", Credentials: sansanTestCredentials,
		Input: map[string]any{"startTime": "2026-01-01T10:00:01+09:00", "endTime": "2026-01-01T11:00:00+09:00", "type": "meeting", "externalAttendees": []any{"a"}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sansan.get_current_user", Credentials: sansanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "authorization_failed")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sansan-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sansan.unknown", Credentials: sansanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
