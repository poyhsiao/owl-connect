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

const neetoCalTestCredentials = `{"apiKey":"neetocal-secret","subdomain":"demo"}`

func newNeetoCalTestExecutor(t *testing.T, handler http.HandlerFunc) *neetoCalExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNeetoCalExecutor()
	executor.client = server.Client()
	executor.baseURLForSubdomain = func(_ string) string { return server.URL }

	return executor
}

func TestNeetoCalActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotQuery, gotKey string
	executor := newNeetoCalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotKey = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Api-Key")
		switch {
		case gotPath == "/meetings":
			_, _ = io.WriteString(w, `{"meetings":[{"sid":"m1"}],"pagination":{"page":1}}`)
		case gotPath == "/bookings":
			_, _ = io.WriteString(w, `{"bookings":[{"sid":"b1"}],"pagination":null}`)
		case strings.HasSuffix(gotPath, "/slots"):
			_, _ = io.WriteString(w, `{"slots":["09:00"]}`)
		default:
			_, _ = io.WriteString(w, `{"sid":"m1"}`)
		}
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"neetocal.list_scheduling_links", http.MethodGet, "/meetings", map[string]any{"pageNumber": float64(1), "hostEmails": []any{"a@b.com"}}},
		{"neetocal.get_scheduling_link", http.MethodGet, "/meetings/m1", map[string]any{"schedulingLinkSid": "m1"}},
		{"neetocal.list_bookings", http.MethodGet, "/bookings", map[string]any{"type": "upcoming"}},
		{"neetocal.get_booking", http.MethodGet, "/bookings/b1", map[string]any{"bookingSid": "b1"}},
		{"neetocal.list_available_slots", http.MethodGet, "/meetings/m1/slots", map[string]any{"schedulingLinkSid": "m1", "timeZone": "UTC", "year": float64(2026), "month": float64(12)}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: neetoCalTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "neetocal-secret" || out == nil {
				t.Errorf("got %s %s?%s key=%q out=%#v", gotMethod, gotPath, gotQuery, gotKey, out)
			}
		})
	}
}

func TestNeetoCalErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newNeetoCalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"invalid neetocal-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetocal.get_booking", Credentials: neetoCalTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetocal.list_bookings", Credentials: `{"apiKey":"k","subdomain":"https://evil.com"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetocal.list_bookings", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetocal.unknown", Credentials: neetoCalTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetocal.list_bookings", Credentials: neetoCalTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "neetocal-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
