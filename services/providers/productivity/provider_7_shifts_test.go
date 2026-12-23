package productivity

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sevenShiftsTestCredentials = `{"apiKey":"test-key","companyGuid":"guid-1"}`

func newSevenShiftsTestExecutor(t *testing.T, handler http.HandlerFunc) *sevenShiftsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSevenShiftsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestSevenShiftsActions(t *testing.T) {
	t.Parallel()

	var gotAuth, gotGUID, gotVersion string
	var gotQuery url.Values
	executor := newSevenShiftsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotGUID = r.Header.Get("x-company-guid")
		gotVersion = r.Header.Get("x-api-version")
		gotQuery = r.URL.Query()
		switch r.URL.Path {
		case "/v2/whoami":
			_, _ = w.Write([]byte(`{"data":{"identity_id":7,"users":[{"id":1,"identity_id":2,"company_id":3,"first_name":"Ada","last_name":"Lovelace","email":"ada@example.com","active":true}]}}`))
		case "/v2/company/5/locations":
			_, _ = w.Write([]byte(`{"data":[{"id":10,"name":"Main"}],"meta":{"cursor":{"current":"c","prev":null,"next":"n","count":2}}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "7_shifts.retrieve_identity",
		Credentials: sevenShiftsTestCredentials,
	})
	if err != nil {
		t.Fatalf("retrieve_identity: %v", err)
	}
	identity := out.(map[string]any)["identity"].(map[string]any)
	if identity["identityId"] != 7 {
		t.Fatalf("identity = %#v", identity)
	}
	user := identity["users"].([]any)[0].(map[string]any)
	if user["firstName"] != "Ada" || user["active"] != true {
		t.Fatalf("user = %#v", user)
	}
	if gotAuth != "Bearer test-key" || gotGUID != "guid-1" {
		t.Fatalf("headers = %q %q", gotAuth, gotGUID)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "7_shifts.list_locations",
		Input:       map[string]any{"company_id": float64(5), "apiVersion": "2024-01-01", "deleted": true, "limit": float64(25)},
		Credentials: sevenShiftsTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_locations: %v", err)
	}
	locations := out.(map[string]any)
	if len(locations["locations"].([]any)) != 1 {
		t.Fatalf("locations = %#v", locations)
	}
	cursor := locations["cursor"].(map[string]any)
	if cursor["next"] != "n" || cursor["count"] != float64(2) {
		t.Fatalf("cursor = %#v", cursor)
	}
	if gotVersion != "2024-01-01" || gotQuery.Get("deleted") != "true" || gotQuery.Get("limit") != "25" {
		t.Fatalf("version = %q query = %#v", gotVersion, gotQuery)
	}
}

func TestSevenShiftsInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newSevenShiftsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "7_shifts.list_locations",
		Credentials: sevenShiftsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestSevenShiftsUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newSevenShiftsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "7_shifts.list_companies",
		Credentials: sevenShiftsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	executor = newSevenShiftsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "7_shifts.list_companies",
		Credentials: sevenShiftsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestSevenShiftsCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newSevenShiftsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "7_shifts.list_companies",
		Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "7_shifts.unknown",
		Credentials: sevenShiftsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
