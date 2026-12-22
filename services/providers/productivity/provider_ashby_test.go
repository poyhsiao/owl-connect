package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ashbyTestCredentials = `{"apiKey":"secret"}`

func newAshbyTestExecutor(t *testing.T, handler http.HandlerFunc) *AshbyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &AshbyExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestAshbyAPIKeyInfo(t *testing.T) {
	t.Parallel()

	executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/apiKey.info" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		if got := r.Header.Get("Accept"); got != "application/json; version=1" {
			t.Errorf("Accept = %q", got)
		}
		_, _ = io.WriteString(w, `{"success":true,"results":{"title":"production","createdAt":"2026-01-01","scopes":["jobsRead","candidatesRead"],"extra":1}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ashby.api_key_info",
		Credentials: ashbyTestCredentials,
	})
	if err != nil {
		t.Fatalf("api_key_info: %v", err)
	}
	info := out.(map[string]any)["apiKey"].(map[string]any)
	if info["title"] != "production" || info["createdAt"] != "2026-01-01" {
		t.Fatalf("apiKey = %#v", info)
	}
	scopes := info["scopes"].([]string)
	if len(scopes) != 2 || scopes[0] != "jobsRead" {
		t.Fatalf("scopes = %#v", scopes)
	}
}

func TestAshbyListJobs(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/job.list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"success":true,"results":[{"id":"job_1"}],"moreDataAvailable":true,"nextCursor":"cursor_2","syncToken":"sync_1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ashby.list_jobs",
		Credentials: ashbyTestCredentials,
		Input: map[string]any{
			"limit":       10,
			"status":      []any{"Open"},
			"expand":      []any{"location"},
			"openedAfter": 123,
		},
	})
	if err != nil {
		t.Fatalf("list_jobs: %v", err)
	}
	if request["limit"] != float64(10) || request["openedAfter"] != float64(123) {
		t.Fatalf("request = %#v", request)
	}
	if _, ok := request["status"].([]any); !ok {
		t.Fatalf("status = %#v", request["status"])
	}
	page := out.(map[string]any)["page"].(map[string]any)
	if page["moreDataAvailable"] != true || page["nextCursor"] != "cursor_2" || page["syncToken"] != "sync_1" {
		t.Fatalf("page = %#v", page)
	}
	if jobs := out.(map[string]any)["jobs"].([]any); len(jobs) != 1 {
		t.Fatalf("jobs = %#v", jobs)
	}
}

func TestAshbyListCandidates(t *testing.T) {
	t.Parallel()

	executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/candidate.list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"success":true,"results":[{"id":"cand_1"}],"moreDataAvailable":false}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ashby.list_candidates",
		Credentials: ashbyTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_candidates: %v", err)
	}
	if candidates := out.(map[string]any)["candidates"].([]any); len(candidates) != 1 {
		t.Fatalf("candidates = %#v", candidates)
	}
	page := out.(map[string]any)["page"].(map[string]any)
	if page["moreDataAvailable"] != false || page["nextCursor"] != nil {
		t.Fatalf("page = %#v", page)
	}
}

func TestAshbySearchCandidates(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/candidate.search" {
			t.Errorf("path = %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"success":true,"results":[{"id":"cand_1"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ashby.search_candidates",
		Credentials: ashbyTestCredentials,
		Input:       map[string]any{"email": "person@example.com"},
	})
	if err != nil {
		t.Fatalf("search_candidates: %v", err)
	}
	if request["email"] != "person@example.com" {
		t.Fatalf("request = %#v", request)
	}
	if candidates := out.(map[string]any)["candidates"].([]any); len(candidates) != 1 {
		t.Fatalf("candidates = %#v", candidates)
	}
}

func TestAshbyInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Ashby")
	})

	tests := []struct {
		name  string
		input map[string]any
	}{
		{"search without identifiers", map[string]any{}},
		{"fractional limit", map[string]any{"limit": 1.5}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			action := "ashby.search_candidates"
			if test.name == "fractional limit" {
				action = "ashby.list_jobs"
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    action,
				Credentials: ashbyTestCredentials,
				Input:       test.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAshbyApplicationError(t *testing.T) {
	t.Parallel()

	executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"success":false,"error":{"code":"invalid_request","message":"bad cursor"}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ashby.list_jobs",
		Credentials: ashbyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
}

func TestAshbyUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"bad request", http.StatusBadRequest, "provider_error", http.StatusBadRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"upstream failure"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "ashby.list_jobs",
				Credentials: ashbyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestAshbyMalformedResponse(t *testing.T) {
	t.Parallel()

	executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"success":true,"results":"not a list"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ashby.list_jobs",
		Credentials: ashbyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAshbyCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling Ashby")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "ashby.list_jobs",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAshbyUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newAshbyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach Ashby")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ashby.get_job",
		Credentials: ashbyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
