package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ticketmasterTestCredentials = `{"apiKey":"ticketmaster-secret"}`

func newTicketmasterTestExecutor(t *testing.T, handler http.HandlerFunc) *ticketmasterExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTicketmasterExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTicketmasterActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "ticketmaster.get_events", input: map[string]any{"keyword": "concert", "size": float64(5)}, wantPath: "/discovery/v2/events.json", wantQuery: map[string]string{"keyword": "concert", "size": "5"}},
		{action: "ticketmaster.get_event_details", input: map[string]any{"id": "ev1"}, wantPath: "/discovery/v2/events/ev1.json"},
		{action: "ticketmaster.get_event_images", input: map[string]any{"id": "ev1"}, wantPath: "/discovery/v2/events/ev1/images.json"},
		{action: "ticketmaster.get_attractions", input: map[string]any{"keyword": "band"}, wantPath: "/discovery/v2/attractions.json", wantQuery: map[string]string{"keyword": "band"}},
		{action: "ticketmaster.get_attraction_details", input: map[string]any{"id": "at1"}, wantPath: "/discovery/v2/attractions/at1.json"},
		{action: "ticketmaster.get_venues", input: map[string]any{"city": "Taipei"}, wantPath: "/discovery/v2/venues.json", wantQuery: map[string]string{"city": "Taipei"}},
		{action: "ticketmaster.get_venue_details", input: map[string]any{"id": "ven1"}, wantPath: "/discovery/v2/venues/ven1.json"},
		{action: "ticketmaster.get_suggestions", input: map[string]any{"keyword": "show"}, wantPath: "/discovery/v2/suggest", wantQuery: map[string]string{"keyword": "show"}},
		{action: "ticketmaster.get_classifications", wantPath: "/discovery/v2/classifications.json"},
		{action: "ticketmaster.get_classification_details", input: map[string]any{"id": "cl1"}, wantPath: "/discovery/v2/classifications/cl1.json"},
		{action: "ticketmaster.get_segment_details", input: map[string]any{"id": "sg1"}, wantPath: "/discovery/v2/segments/sg1.json"},
		{action: "ticketmaster.get_genre_details", input: map[string]any{"id": "gn1"}, wantPath: "/discovery/v2/genres/gn1.json"},
		{action: "ticketmaster.get_subgenre_details", input: map[string]any{"id": "sub1"}, wantPath: "/discovery/v2/subgenres/sub1.json"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTicketmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.URL.Query().Get("apikey"); got != "ticketmaster-secret" {
					t.Errorf("apikey = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"id":"ev1","name":"Concert","_embedded":{"events":[{"id":"ev1","name":"Concert"}]},"images":[{"url":"https://img.test/1.jpg"}],"page":{"size":1}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: ticketmasterTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTicketmasterSpecialActions(t *testing.T) {
	t.Parallel()

	imageExecutor := newTicketmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/partners/v1/events/ev1/images/HOST/map" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("apikey"); got != "ticketmaster-secret" {
			t.Errorf("apikey = %q", got)
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("jpeg-bytes"))
	})
	out, err := imageExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ticketmaster.get_section_map_image", Credentials: ticketmasterTestCredentials,
		Input: map[string]any{"eventId": "ev1", "systemId": "HOST"},
	})
	if err != nil {
		t.Fatalf("section map: %v", err)
	}
	if record := out.(map[string]any); record["imageAvailable"] != true || record["imageBase64"] == "" {
		t.Fatalf("section map output = %v", record)
	}

	seasonExecutor := newTicketmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/sth-customer/ticketing_services.aspx") {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("apikey"); got != "ticketmaster-secret" {
			t.Errorf("apikey = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"status":"OK","data":{"id":1}}`))
	})
	out, err = seasonExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ticketmaster.execute_season_ticketing_command", Credentials: ticketmasterTestCredentials,
		Input: map[string]any{"header": map[string]any{"srcSysName": "owl"}, "command": map[string]any{"cmd": "PING", "dsn": "db1"}, "pollDelayMs": float64(0)},
	})
	if err != nil {
		t.Fatalf("season command: %v", err)
	}
	if record := out.(map[string]any); record["status"] != "OK" || record["queued"] != false {
		t.Fatalf("season output = %v", record)
	}
}

func TestTicketmasterValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTicketmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"fault":{"detail":"ticketmaster-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticketmaster.get_events", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticketmaster.get_event_details", Credentials: ticketmasterTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticketmaster.get_events", Credentials: ticketmasterTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ticketmaster-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticketmaster.unknown", Credentials: ticketmasterTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
