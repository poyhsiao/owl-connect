package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const breezeTestCredentials = `{"apiKey":"breeze-key","subdomain":"acme"}`

func newBreezeTestExecutor(t *testing.T, handler http.HandlerFunc) *breezeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBreezeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func breezeExecute(executor *breezeExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBreezeActions(t *testing.T) {
	t.Parallel()

	var method, path, apiKey string
	var query url.Values
	response := `[]`
	executor := newBreezeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, apiKey, query = r.Method, r.URL.Path, r.Header.Get("Api-key"), r.URL.Query()
		_, _ = io.WriteString(w, response)
	})

	response = `[{"id":"1","first_name":"Ada"}]`
	out, err := breezeExecute(executor, "breeze.list_people", map[string]any{
		"details":     true,
		"limit":       float64(10),
		"offset":      float64(5),
		"filter_json": map[string]any{"tag": "member"},
	}, breezeTestCredentials)
	if err != nil {
		t.Fatalf("list_people: %v", err)
	}
	if method != http.MethodGet || path != "/api/people" || apiKey != "breeze-key" {
		t.Fatalf("request = %s %s key=%s", method, path, apiKey)
	}
	for key, want := range map[string]string{"details": "1", "limit": "10", "offset": "5", "filter_json": `{"tag":"member"}`} {
		if got := query.Get(key); got != want {
			t.Fatalf("query[%s] = %q, want %q", key, got, want)
		}
	}
	if len(out.(map[string]any)["people"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"id":"7","first_name":"Ada"}`
	out, err = breezeExecute(executor, "breeze.get_person", map[string]any{"person_id": float64(7), "details": false}, breezeTestCredentials)
	if err != nil {
		t.Fatalf("get_person: %v", err)
	}
	if path != "/api/people/7" || query.Get("details") != "0" {
		t.Fatalf("get_person = %s %v", path, query)
	}
	if out.(map[string]any)["person"].(map[string]any)["id"] != "7" {
		t.Fatalf("get_person out = %#v", out)
	}

	response = `[{"id":"1","name":"Name","fields":[]}]`
	out, err = breezeExecute(executor, "breeze.list_profile_fields", nil, breezeTestCredentials)
	if err != nil || path != "/api/profile" || len(out.(map[string]any)["sections"].([]any)) != 1 {
		t.Fatalf("list_profile_fields: path=%s out=%#v err=%v", path, out, err)
	}

	response = `[{"id":"1","name":"member"}]`
	_, err = breezeExecute(executor, "breeze.list_tags", map[string]any{"folder_id": float64(3)}, breezeTestCredentials)
	if err != nil || path != "/api/tags/list_tags" || query.Get("folder_id") != "3" {
		t.Fatalf("list_tags: path=%s query=%v err=%v", path, query, err)
	}

	response = `[{"id":"1","name":"Groups"}]`
	_, err = breezeExecute(executor, "breeze.list_tag_folders", nil, breezeTestCredentials)
	if err != nil || path != "/api/tags/list_folders" {
		t.Fatalf("list_tag_folders: path=%s err=%v", path, err)
	}
}

func TestBreezeSubdomainValidation(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]string{
		"acme":                         "acme",
		"ACME.breezechms.com":          "acme",
		"https://acme.breezechms.com/": "acme",
	} {
		got, err := breezeNormalizeSubdomain(value)
		if err != nil || got != want {
			t.Fatalf("breezeNormalizeSubdomain(%q) = %q, %v", value, got, err)
		}
	}
	for _, value := range []string{"", "bad space", "acme/other"} {
		if _, err := breezeNormalizeSubdomain(value); err == nil {
			t.Fatalf("breezeNormalizeSubdomain(%q) succeeded", value)
		}
	}
	if breezeBuildBaseURL("acme") != "https://acme.breezechms.com" {
		t.Fatalf("base url = %s", breezeBuildBaseURL("acme"))
	}
}

func TestBreezeInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBreezeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, input := range []map[string]any{{}, {"person_id": float64(0)}, {"person_id": float64(-1)}, {"person_id": float64(1.5)}, {"person_id": "1"}} {
		_, err := breezeExecute(executor, "breeze.get_person", input, breezeTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := breezeExecute(executor, "breeze.unknown", nil, breezeTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBreezeUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"server error", http.StatusInternalServerError, `oops`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBreezeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := breezeExecute(executor, "breeze.list_people", nil, breezeTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestBreezeUpstreamErrorsRedactSecret(t *testing.T) {
	t.Parallel()

	executor := newBreezeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid breeze-key"}`)
	})
	_, err := breezeExecute(executor, "breeze.list_people", nil, breezeTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "breeze-key") {
		t.Fatalf("upstream error leaked credential: %v", err)
	}
}

func TestBreezeInvalidPayload(t *testing.T) {
	t.Parallel()

	for _, body := range []string{`{}`, `[1]`, `not json`} {
		executor := newBreezeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})
		_, err := breezeExecute(executor, "breeze.list_people", nil, breezeTestCredentials)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestBreezeCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBreezeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "  ", "not json", `{"apiKey":"  ","subdomain":"acme"}`, `{"apiKey":"key"}`} {
		_, err := breezeExecute(executor, "breeze.list_people", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBreezeQueryIdentity(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := newBreezeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `[{"id":"1","name":"Name"}]`)
	})
	identity, err := executor.QueryIdentity(context.Background(), breezeTestCredentials)
	if err != nil || identity != "breeze:acme" {
		t.Fatalf("identity = %q, err = %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), breezeTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
