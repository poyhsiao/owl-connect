package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const amiliaTestCredentials = `{"apiKey":"jwt","organization":"forest-experts"}`

func amiliaTestExecutor(t *testing.T, handler http.HandlerFunc) *amiliaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &amiliaExecutor{client: server.Client(), baseURL: server.URL}
}

func amiliaExecute(executor *amiliaExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAmiliaRequests(t *testing.T) {
	t.Parallel()
	var path, query, authorization string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		path, query, authorization = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/v3/en/org/forest-experts/programs":
			_, _ = io.WriteString(w, `{"Items":[{"Id":1}],"Paging":{"TotalCount":3,"Next":"https://next"}}`)
		case "/api/v3/en/org/forest-experts/programs/5":
			_, _ = io.WriteString(w, `{"Id":5,"Name":"Camp"}`)
		case "/api/v3/en/org/forest-experts/programs/5/activities":
			_, _ = io.WriteString(w, `[{"Id":1}]`)
		case "/api/v3/en/org/forest-experts/activities/7":
			_, _ = io.WriteString(w, `{"Id":7}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	executor := &amiliaExecutor{client: server.Client(), baseURL: server.URL}

	out, err := amiliaExecute(executor, "amilia.list_programs", map[string]any{
		"showHidden":   true,
		"showArchived": false,
		"page":         1,
		"perPage":      2,
	}, amiliaTestCredentials)
	if err != nil {
		t.Fatalf("list programs: %v", err)
	}
	if path != "/api/v3/en/org/forest-experts/programs" || query != "page=1&perPage=2&showArchived=false&showHidden=true" || authorization != "Bearer jwt" {
		t.Fatalf("request = %s?%s auth=%s", path, query, authorization)
	}
	list := out.(map[string]any)
	if len(list["programs"].([]any)) != 1 || list["paging"].(map[string]any)["totalCount"] != float64(3) || list["paging"].(map[string]any)["next"] != "https://next" {
		t.Fatalf("out = %#v", out)
	}

	out, err = amiliaExecute(executor, "amilia.get_program", map[string]any{"programId": 5}, amiliaTestCredentials)
	if err != nil {
		t.Fatalf("get program: %v", err)
	}
	if path != "/api/v3/en/org/forest-experts/programs/5" || out.(map[string]any)["program"].(map[string]any)["Name"] != "Camp" {
		t.Fatalf("path = %s out = %#v", path, out)
	}

	out, err = amiliaExecute(executor, "amilia.list_program_activities", map[string]any{"programId": 5, "showTaxes": true}, amiliaTestCredentials)
	if err != nil {
		t.Fatalf("list activities: %v", err)
	}
	if path != "/api/v3/en/org/forest-experts/programs/5/activities" || query != "showTaxes=true" {
		t.Fatalf("request = %s?%s", path, query)
	}
	activities := out.(map[string]any)
	if len(activities["activities"].([]any)) != 1 || activities["paging"].(map[string]any)["totalCount"] != nil {
		t.Fatalf("out = %#v", out)
	}

	out, err = amiliaExecute(executor, "amilia.get_activity", map[string]any{"activityId": 7, "showTaxes": false}, amiliaTestCredentials)
	if err != nil {
		t.Fatalf("get activity: %v", err)
	}
	if path != "/api/v3/en/org/forest-experts/activities/7" || query != "showTaxes=false" || out.(map[string]any)["activity"].(map[string]any)["Id"] != float64(7) {
		t.Fatalf("path = %s?%s out = %#v", path, query, out)
	}
}

func TestAmiliaNotFoundIsInvalidInput(t *testing.T) {
	t.Parallel()
	executor := amiliaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"Message":"Program not found"}`)
	})
	_, err := amiliaExecute(executor, "amilia.get_program", map[string]any{"programId": 9}, amiliaTestCredentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if !strings.Contains(err.Error(), "Program not found") {
		t.Fatalf("err = %v", err)
	}
}

func TestAmiliaInvalidInput(t *testing.T) {
	t.Parallel()
	executor := amiliaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"amilia.get_program", map[string]any{}},
		{"amilia.get_program", map[string]any{"programId": 0}},
		{"amilia.list_program_activities", map[string]any{}},
		{"amilia.list_program_activities", map[string]any{"programId": 1, "page": 0}},
		{"amilia.list_programs", map[string]any{"perPage": 1.5}},
		{"amilia.get_activity", map[string]any{}},
	} {
		_, err := amiliaExecute(executor, test.action, test.input, amiliaTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := amiliaExecute(executor, "amilia.unknown", nil, amiliaTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAmiliaUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"Message":"amilia says no"}`)
	})
	executor := &amiliaExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "provider_error"},
		{http.StatusNotFound, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := amiliaExecute(executor, "amilia.list_programs", map[string]any{}, amiliaTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAmiliaCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := amiliaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	longOrganization := strings.Repeat("a", 201)
	for _, credentials := range []string{
		"",
		"not-json",
		`{}`,
		`{"apiKey":"  ","organization":"org"}`,
		`{"apiKey":"jwt"}`,
		`{"apiKey":"jwt","organization":"  "}`,
		`{"apiKey":"jwt","organization":"` + longOrganization + `"}`,
	} {
		_, err := amiliaExecute(executor, "amilia.list_programs", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAmiliaInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, response := range map[string]string{
		"items not an array": `{"Items":{}}`,
		"program not object": `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := amiliaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, response)
			})
			action := "amilia.list_programs"
			input := map[string]any{}
			if name == "program not object" {
				action, input = "amilia.get_program", map[string]any{"programId": 1}
			}
			_, err := amiliaExecute(executor, action, input, amiliaTestCredentials)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}
