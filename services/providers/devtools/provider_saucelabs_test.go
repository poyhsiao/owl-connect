package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const saucelabsTestCredentials = `{"apiKey":"sauce-secret","values":{"username":"alice","dataCenter":"us-west-1"}}`

type saucelabsTestTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (t saucelabsTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = t.target.Scheme
	clone.URL.Host = t.target.Host
	clone.Host = t.target.Host
	return t.base.RoundTrip(clone)
}

func newSaucelabsTestExecutor(t *testing.T, handler http.HandlerFunc) *saucelabsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	target, _ := url.Parse(server.URL)
	executor := NewSaucelabsExecutor()
	executor.client = &http.Client{Transport: saucelabsTestTransport{target: target, base: server.Client().Transport}}
	return executor
}

func TestSaucelabsActions(t *testing.T) {
	t.Parallel()

	executor := newSaucelabsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		wantAuth := "Basic " + "YWxpY2U6c2F1Y2Utc2VjcmV0"
		if got := r.Header.Get("Authorization"); got != wantAuth {
			t.Errorf("authorization = %s, want %s", got, wantAuth)
		}
		switch r.URL.Path {
		case "/rest/v1/alice/jobs":
			if r.URL.Query().Get("limit") != "5" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"jobs":[{"id":"j1"}]}`))
		case "/rest/v1/alice/jobs/j1":
			if r.Method == http.MethodPut {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = w.Write([]byte(`{"id":"j1"}`))
		case "/rest/v1/alice/jobs/j1/assets":
			_, _ = w.Write([]byte(`{"assets":{"video.mp4":"url"}}`))
		case "/v2/builds/saucelabs/":
			if r.URL.Query().Get("status") != "passed,failed" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"builds":[{"id":"b1"}],"meta":{"total":1}}`))
		case "/v2/builds/saucelabs/b1/":
			_, _ = w.Write([]byte(`{"id":"b1"}`))
		case "/v2/builds/saucelabs/b1/jobs/":
			_, _ = w.Write([]byte(`{"jobs":[{"id":"j1"}]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"saucelabs.list_jobs", map[string]any{"limit": 5}, "jobs"},
		{"saucelabs.get_job", map[string]any{"job_id": "j1"}, "job"},
		{"saucelabs.update_job", map[string]any{"job_id": "j1", "passed": true}, "job"},
		{"saucelabs.list_job_assets", map[string]any{"job_id": "j1"}, "assets"},
		{"saucelabs.list_builds", map[string]any{"build_source": "saucelabs", "status": []any{"passed", "failed"}}, "builds"},
		{"saucelabs.get_build", map[string]any{"build_source": "saucelabs", "build_id": "b1"}, "build"},
		{"saucelabs.list_build_jobs", map[string]any{"build_source": "saucelabs", "build_id": "b1"}, "jobs"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: saucelabsTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s = %#v", tc.action, out)
		}
	}
}

func TestSaucelabsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSaucelabsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad sauce-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saucelabs.list_jobs", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saucelabs.list_jobs", Credentials: `{"apiKey":"k","values":{"username":"alice","dataCenter":"mars"}}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saucelabs.update_job", Credentials: saucelabsTestCredentials,
		Input: map[string]any{"job_id": "j1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saucelabs.list_jobs", Credentials: saucelabsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sauce-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saucelabs.unknown", Credentials: saucelabsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
