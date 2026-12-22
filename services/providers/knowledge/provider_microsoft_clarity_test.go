package knowledge

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const microsoftClarityTestCredentials = `{"apiKey":"secret"}`

func newMicrosoftClarityTestExecutor(t *testing.T, handler http.HandlerFunc) *MicrosoftClarityExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &MicrosoftClarityExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestMicrosoftClarityExportLiveInsights(t *testing.T) {
	t.Parallel()

	executor := newMicrosoftClarityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/export-data/api/v1/project-live-insights" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		query := r.URL.Query()
		if query.Get("numOfDays") != "2" {
			t.Fatalf("numOfDays = %q", query.Get("numOfDays"))
		}
		if query.Get("dimension1") != "Browser" || query.Get("dimension2") != "Country/Region" {
			t.Fatalf("dimensions = %#v", query)
		}
		if _, ok := query["dimension3"]; ok {
			t.Fatalf("dimension3 sent = %#v", query["dimension3"])
		}
		_, _ = w.Write([]byte(`[{"metricName":"Traffic","information":[{"sessions":10}]}]`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "microsoft_clarity.export_live_insights",
		Credentials: microsoftClarityTestCredentials,
		Input: map[string]any{
			"numOfDays":  float64(2),
			"dimension1": "Browser",
			"dimension2": "Country/Region",
		},
	})
	if err != nil {
		t.Fatalf("export_live_insights: %v", err)
	}

	insights := out.(map[string]any)["insights"].([]any)
	group := insights[0].(map[string]any)
	if group["metricName"] != "Traffic" {
		t.Fatalf("group = %#v", group)
	}
}

func TestMicrosoftClarityInputValidation(t *testing.T) {
	t.Parallel()

	executor := newMicrosoftClarityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name  string
		input map[string]any
	}{
		{name: "missing numOfDays", input: map[string]any{}},
		{name: "numOfDays zero", input: map[string]any{"numOfDays": float64(0)}},
		{name: "numOfDays four", input: map[string]any{"numOfDays": float64(4)}},
		{name: "numOfDays not integer", input: map[string]any{"numOfDays": 1.5}},
		{name: "dimension2 without 1", input: map[string]any{"numOfDays": float64(1), "dimension2": "Browser"}},
		{name: "dimension3 without 2", input: map[string]any{"numOfDays": float64(1), "dimension1": "Browser", "dimension3": "OS"}},
		{name: "duplicate dimension", input: map[string]any{"numOfDays": float64(1), "dimension1": "OS", "dimension2": "OS"}},
		{name: "unsupported dimension", input: map[string]any{"numOfDays": float64(1), "dimension1": "Nope"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "microsoft_clarity.export_live_insights",
				Credentials: microsoftClarityTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestMicrosoftClarityCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMicrosoftClarityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "microsoft_clarity.export_live_insights",
			Credentials: credentials,
			Input:       map[string]any{"numOfDays": float64(1)},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestMicrosoftClarityUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"message":"bad key"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusBadRequest, body: `{"detail":"bad"}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newMicrosoftClarityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "microsoft_clarity.export_live_insights",
				Credentials: microsoftClarityTestCredentials,
				Input:       map[string]any{"numOfDays": float64(1)},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestMicrosoftClarityInvalidResponses(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"invalid json":    `not json`,
		"object":          `{"insights":[]}`,
		"non object item": `[1]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			executor := newMicrosoftClarityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "microsoft_clarity.export_live_insights",
				Credentials: microsoftClarityTestCredentials,
				Input:       map[string]any{"numOfDays": float64(1)},
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestMicrosoftClarityUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newMicrosoftClarityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_clarity.other"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
