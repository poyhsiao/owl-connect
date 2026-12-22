package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const acuityTestCredentials = `{"apiKey":"test-key","userId":"123"}`

func newAcuityTestExecutor(t *testing.T, handler http.HandlerFunc) *acuityExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAcuitySchedulingExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAcuityActions(t *testing.T) {
	t.Parallel()

	var gotAuth string
	var gotQuery url.Values
	var createBody map[string]any
	executor := newAcuityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.Query()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me":
			_, _ = w.Write([]byte(`{"id":42,"name":"Studio","email":"a@b.c"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/availability/dates":
			_, _ = w.Write([]byte(`[{"date":"2026-01-01"},{"date":"2026-01-02"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/appointments":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &createBody)
			_, _ = w.Write([]byte(`{"id":7,"firstName":"Ada","canceled":false}`))
		case r.Method == http.MethodPut && r.URL.Path == "/appointments/7/cancel":
			_, _ = w.Write([]byte(`{"id":7,"firstName":"Ada"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("123:test-key"))
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acuity_scheduling.get_account",
		Credentials: acuityTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	account := out.(map[string]any)["account"].(map[string]any)
	if account["id"] != 42 || account["name"] != "Studio" || gotAuth != wantAuth {
		t.Fatalf("account = %#v auth = %q", account, gotAuth)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acuity_scheduling.list_available_dates",
		Input:       map[string]any{"appointmentTypeId": float64(5), "addonIds": []any{float64(1), float64(2)}, "month": "2026-01"},
		Credentials: acuityTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_available_dates: %v", err)
	}
	if dates := out.(map[string]any)["dates"].([]any); len(dates) != 2 || dates[0] != "2026-01-01" {
		t.Fatalf("dates = %#v", dates)
	}
	if addons := gotQuery["addonIDs[]"]; len(addons) != 2 || addons[1] != "2" || gotQuery.Get("appointmentTypeID") != "5" {
		t.Fatalf("query = %#v", gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "acuity_scheduling.create_appointment",
		Input: map[string]any{
			"datetime":          "2026-02-01T10:00:00",
			"appointmentTypeId": float64(5),
			"email":             "ada@example.com",
			"admin":             true,
			"calendarId":        float64(3),
		},
		Credentials: acuityTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_appointment: %v", err)
	}
	if createBody["appointmentTypeID"] != float64(5) || createBody["email"] != "ada@example.com" || createBody["calendarID"] != float64(3) {
		t.Fatalf("body = %#v", createBody)
	}
	if gotQuery.Get("admin") != "true" {
		t.Fatalf("query = %#v", gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acuity_scheduling.cancel_appointment",
		Input:       map[string]any{"appointmentId": float64(7), "noShow": true},
		Credentials: acuityTestCredentials,
	})
	if err != nil {
		t.Fatalf("cancel_appointment: %v", err)
	}
	if appointment := out.(map[string]any)["appointment"].(map[string]any); appointment["canceled"] != true {
		t.Fatalf("appointment = %#v", appointment)
	}
}

func TestAcuityInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAcuityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acuity_scheduling.get_appointment",
		Credentials: acuityTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestAcuityUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newAcuityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acuity_scheduling.get_account",
		Credentials: acuityTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	executor = newAcuityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acuity_scheduling.get_account",
		Credentials: acuityTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestAcuityCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAcuityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acuity_scheduling.get_account",
		Credentials: `{"apiKey":"test-key"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "acuity_scheduling.unknown",
		Credentials: acuityTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
