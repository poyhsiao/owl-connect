package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const centralStationCRMTestCredentials = `{"apiKey":"crm-key","account":"acme"}`

func centralStationCRMTestExecutor(t *testing.T, handler http.HandlerFunc) *centralStationCRMExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCentralStationCRMExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func centralStationCRMExecute(executor *centralStationCRMExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCentralStationCRMGetUser(t *testing.T) {
	t.Parallel()
	executor := centralStationCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" || r.Header.Get("x-apikey") != "crm-key" {
			t.Errorf("request = %s %s %v", r.Method, r.URL.Path, r.Header)
		}
		_, _ = io.WriteString(w, `{"id":7,"first":"Ada","last":"Lovelace","login":"ada@example.com","current_account":"acme"}`)
	})

	out, err := centralStationCRMExecute(executor, "central_station_crm.get_user", nil, centralStationCRMTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := out.(map[string]any)
	user := result["user"].(map[string]any)
	if user["id"] != int64(7) || user["first"] != "Ada" {
		t.Fatalf("user = %#v", user)
	}
	if _, ok := result["raw"].(map[string]any); !ok {
		t.Fatalf("raw = %#v", result)
	}
}

func TestCentralStationCRMListPeople(t *testing.T) {
	t.Parallel()
	executor := centralStationCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/people" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("tag_id") != "5" {
			t.Errorf("request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `[{"person":{"id":1,"first_name":"Ada","name":null,"account_id":3,"raw_only":true}}]`)
	})

	out, err := centralStationCRMExecute(executor, "central_station_crm.list_people", map[string]any{
		"page":   float64(2),
		"tag_id": float64(5),
	}, centralStationCRMTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := out.(map[string]any)
	people := result["people"].([]any)
	person := people[0].(map[string]any)
	if person["id"] != int64(1) || person["first_name"] != "Ada" {
		t.Fatalf("person = %#v", person)
	}
	if value, present := person["name"]; !present || value != nil {
		t.Fatalf("name = %#v (present %v), want explicit null", value, present)
	}
	if _, present := person["raw_only"]; present {
		t.Fatalf("unexpected unnormalized field: %#v", person)
	}
	if result["page"] != 2 || result["perpage"] != nil {
		t.Fatalf("paging = %#v %#v", result["page"], result["perpage"])
	}
}

func TestCentralStationCRMCreatePerson(t *testing.T) {
	t.Parallel()
	var body map[string]any
	executor := centralStationCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/people" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"person":{"id":9,"first_name":"Ada"}}`)
	})

	out, err := centralStationCRMExecute(executor, "central_station_crm.create_person", map[string]any{
		"person": map[string]any{"name": "Lovelace", "first_name": "Ada"},
	}, centralStationCRMTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	person := body["person"].(map[string]any)
	if person["name"] != "Lovelace" {
		t.Fatalf("body = %#v", body)
	}
	result := out.(map[string]any)
	if result["person"].(map[string]any)["id"] != int64(9) {
		t.Fatalf("out = %#v", out)
	}
}

func TestCentralStationCRMUpdateAndDelete(t *testing.T) {
	t.Parallel()
	executor := centralStationCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/deals/12":
			_, _ = io.WriteString(w, `{"deal":{"id":12,"name":"Big"}}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/companies/4":
			_, _ = io.WriteString(w, `{"deleted":true}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := centralStationCRMExecute(executor, "central_station_crm.update_deal", map[string]any{
		"id":   float64(12),
		"deal": map[string]any{"name": "Big"},
	}, centralStationCRMTestCredentials)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if out.(map[string]any)["deal"].(map[string]any)["name"] != "Big" {
		t.Fatalf("update out = %#v", out)
	}

	out, err = centralStationCRMExecute(executor, "central_station_crm.delete_company", map[string]any{"id": float64(4)}, centralStationCRMTestCredentials)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	result := out.(map[string]any)
	if result["deleted"] != true || result["id"] != 4 {
		t.Fatalf("delete out = %#v", out)
	}
}

func TestCentralStationCRMInvalidInput(t *testing.T) {
	t.Parallel()
	executor := centralStationCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"id": float64(0)}, {"id": "1"}} {
		_, err := centralStationCRMExecute(executor, "central_station_crm.get_person", input, centralStationCRMTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := centralStationCRMExecute(executor, "central_station_crm.create_person", map[string]any{"person": "nope"}, centralStationCRMTestCredentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = centralStationCRMExecute(executor, "central_station_crm.unknown", nil, centralStationCRMTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCentralStationCRMUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `[]`, "provider_error"},
		{"invalid payload", http.StatusOK, `{"not":"an array"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := centralStationCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := centralStationCRMExecute(executor, "central_station_crm.list_deals", nil, centralStationCRMTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestCentralStationCRMCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := centralStationCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{
		"",
		"not-json",
		`{"account":"acme"}`,
		`{"apiKey":"crm-key"}`,
		`{"apiKey":"crm-key","account":"  "}`,
		`{"apiKey":"crm-key","account":"https://evil.example.com"}`,
		`{"apiKey":"crm-key","account":"bad/name"}`,
	} {
		_, err := centralStationCRMExecute(executor, "central_station_crm.get_user", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCentralStationCRMBaseURLFromAccount(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"acme":                                "https://acme.centralstationcrm.net/api",
		"ACME":                                "https://acme.centralstationcrm.net/api",
		"acme.centralstationcrm.net":          "https://acme.centralstationcrm.net/api",
		"https://acme.centralstationcrm.net/": "https://acme.centralstationcrm.net/api",
	}
	for account, want := range tests {
		got, err := centralStationCRMBaseURL(account)
		if err != nil {
			t.Fatalf("centralStationCRMBaseURL(%q) = %v", account, err)
		}
		if got != want {
			t.Fatalf("centralStationCRMBaseURL(%q) = %q, want %q", account, got, want)
		}
	}
}
