package productivity

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const streakTestCredentials = `{"apiKey":"secret"}`

func newStreakTestExecutor(t *testing.T, handler http.HandlerFunc) *StreakExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &StreakExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestStreakActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		action    string
		input     map[string]any
		path      string
		query     map[string]string
		payload   string
		outputKey string
		list      bool
	}{
		{
			name:      "current user",
			action:    "streak.get_current_user",
			path:      "/users/me",
			payload:   `{"userKey":"user_1","email":"person@example.com"}`,
			outputKey: "user",
		},
		{
			name:      "list pipelines",
			action:    "streak.list_pipelines",
			input:     map[string]any{"sortBy": "creationTimestamp"},
			path:      "/pipelines",
			query:     map[string]string{"sortBy": "creationTimestamp"},
			payload:   `[{"key":"pipe_1"},{"key":"pipe_2"}]`,
			outputKey: "pipelines",
			list:      true,
		},
		{
			name:      "get pipeline",
			action:    "streak.get_pipeline",
			input:     map[string]any{"pipelineKey": "pipe_1"},
			path:      "/pipelines/pipe_1",
			payload:   `{"key":"pipe_1"}`,
			outputKey: "pipeline",
		},
		{
			name:      "get box",
			action:    "streak.get_box",
			input:     map[string]any{"boxKey": "box_1"},
			path:      "/boxes/box_1",
			payload:   `{"key":"box_1"}`,
			outputKey: "box",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newStreakTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				for name, want := range test.query {
					if got := r.URL.Query().Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: streakTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			record := out.(map[string]any)
			if _, ok := record["raw"]; !ok {
				t.Errorf("output = %#v, want raw", record)
			}
			if test.list {
				if list, ok := record[test.outputKey].([]any); !ok || len(list) != 2 {
					t.Errorf("%s = %#v", test.outputKey, record[test.outputKey])
				}
			} else if _, ok := record[test.outputKey].(map[string]any); !ok {
				t.Errorf("%s = %#v", test.outputKey, record[test.outputKey])
			}
		})
	}
}

func TestStreakInputValidation(t *testing.T) {
	t.Parallel()

	executor := newStreakTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Streak")
	})
	for _, action := range []string{"streak.get_pipeline", "streak.get_box"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Credentials: streakTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestStreakMalformedResponse(t *testing.T) {
	t.Parallel()

	executor := newStreakTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"not":"a pipeline list"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "streak.list_pipelines",
		Credentials: streakTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestStreakUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newStreakTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"upstream failure"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "streak.get_current_user",
				Credentials: streakTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestStreakCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newStreakTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling Streak")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "streak.get_current_user",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestStreakUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newStreakTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach Streak")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "streak.create_box",
		Credentials: streakTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
