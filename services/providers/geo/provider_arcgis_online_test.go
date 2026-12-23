package geo

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const arcgisOnlineTestCredentials = `{"apiKey":"test-token"}`

func newArcgisOnlineTestExecutor(t *testing.T, handler http.HandlerFunc) *arcgisOnlineExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewArcgisOnlineExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestArcgisOnlineGeocodingActions(t *testing.T) {
	t.Parallel()

	queries := map[string]map[string]string{}
	executor := newArcgisOnlineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query := map[string]string{}
		for key := range r.URL.Query() {
			query[key] = r.URL.Query().Get(key)
		}
		queries[r.URL.Path] = query
		switch r.URL.Path {
		case "/suggest":
			_, _ = io.WriteString(w, `{"suggestions":[{"text":"Berlin","magicKey":"abc","isCollection":false}]}`)
		case "/findAddressCandidates":
			_, _ = io.WriteString(w, `{"spatialReference":{"wkid":4326},"candidates":[{"address":"Berlin","location":{"x":13.4,"y":52.5},"score":100}]}`)
		case "/reverseGeocode":
			_, _ = io.WriteString(w, `{"address":{"City":"Berlin"},"location":{"x":13.4,"y":52.5}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	ctx := context.Background()
	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "arcgis_online.suggest",
		Credentials: arcgisOnlineTestCredentials,
		Input: map[string]any{
			"text":                 "Berlin",
			"location":             map[string]any{"longitude": 13.4, "latitude": 52.5},
			"searchExtent":         "1,2,3,4",
			"category":             "City",
			"sourceCountry":        "DEU",
			"preferredLabelValues": "postalCity",
			"countryCode":          "DE",
			"maxSuggestions":       float64(5),
			"returnCollections":    true,
		},
	})
	if err != nil {
		t.Fatalf("suggest: %v", err)
	}
	if suggestions := out.(map[string]any)["suggestions"].([]any); len(suggestions) != 1 {
		t.Fatalf("suggestions = %#v", suggestions)
	}
	query := queries["/suggest"]
	for key, want := range map[string]string{
		"f": "json", "token": "test-token", "text": "Berlin", "location": "13.4,52.5",
		"searchExtent": "1,2,3,4", "category": "City", "sourceCountry": "DEU",
		"preferredLabelValues": "postalCity", "countryCode": "DE",
		"maxSuggestions": "5", "returnCollections": "true",
	} {
		if query[key] != want {
			t.Fatalf("suggest %s = %q, want %q (%v)", key, query[key], want, query)
		}
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "arcgis_online.find_address_candidates",
		Credentials: arcgisOnlineTestCredentials,
		Input: map[string]any{
			"singleLine":   "Berlin",
			"magicKey":     "abc",
			"outFields":    "*",
			"outSr":        float64(4326),
			"maxLocations": float64(10),
			"forStorage":   false,
			"locationType": "rooftop",
		},
	})
	if err != nil {
		t.Fatalf("find_address_candidates: %v", err)
	}
	if candidates := out.(map[string]any)["candidates"].([]any); len(candidates) != 1 {
		t.Fatalf("candidates = %#v", candidates)
	}
	query = queries["/findAddressCandidates"]
	for key, want := range map[string]string{
		"SingleLine": "Berlin", "magicKey": "abc", "outFields": "*", "outSR": "4326",
		"maxLocations": "10", "forStorage": "false", "locationType": "rooftop",
	} {
		if query[key] != want {
			t.Fatalf("findAddressCandidates %s = %q, want %q (%v)", key, query[key], want, query)
		}
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "arcgis_online.reverse_geocode",
		Credentials: arcgisOnlineTestCredentials,
		Input: map[string]any{
			"longitude":            13.4,
			"latitude":             52.5,
			"outSr":                float64(4326),
			"langCode":             "de",
			"forStorage":           true,
			"featureTypes":         "PointAddress",
			"locationType":         "street",
			"preferredLabelValues": "postalCity",
			"outFields":            "City",
			"returnInputLocation":  true,
		},
	})
	if err != nil {
		t.Fatalf("reverse_geocode: %v", err)
	}
	if address := out.(map[string]any)["address"].(map[string]any); address["City"] != "Berlin" {
		t.Fatalf("address = %#v", address)
	}
	query = queries["/reverseGeocode"]
	for key, want := range map[string]string{
		"location": "13.4,52.5", "outSR": "4326", "langCode": "de", "forStorage": "true",
		"featureTypes": "PointAddress", "locationType": "street",
		"preferredLabelValues": "postalCity", "outFields": "City", "returnInputLocation": "true",
	} {
		if query[key] != want {
			t.Fatalf("reverseGeocode %s = %q, want %q (%v)", key, query[key], want, query)
		}
	}
}

func TestArcgisOnlineInputErrors(t *testing.T) {
	t.Parallel()

	executor := newArcgisOnlineTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the upstream must not be called")
	})
	for name, request := range map[string]contract.ExecuteRequest{
		"location not object": {
			ActionID: "arcgis_online.suggest",
			Input:    map[string]any{"text": "Berlin", "location": "13.4,52.5"},
		},
		"location missing latitude": {
			ActionID: "arcgis_online.find_address_candidates",
			Input:    map[string]any{"singleLine": "Berlin", "location": map[string]any{"longitude": 13.4}},
		},
		"reverse missing longitude": {
			ActionID: "arcgis_online.reverse_geocode",
			Input:    map[string]any{"latitude": 52.5},
		},
		"reverse non-numeric latitude": {
			ActionID: "arcgis_online.reverse_geocode",
			Input:    map[string]any{"longitude": 13.4, "latitude": "north"},
		},
	} {
		request.Credentials = arcgisOnlineTestCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}

func TestArcgisOnlineUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := ""
	executor := newArcgisOnlineTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	run := func() error {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "arcgis_online.suggest",
			Credentials: arcgisOnlineTestCredentials,
			Input:       map[string]any{"text": "Berlin"},
		})
		return err
	}

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	providertest.AssertRuntimeCode(t, run(), "rate_limited")

	status, body = http.StatusOK, `{"error":{"code":498,"message":"Invalid token"}}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusBadRequest, `{"error":{"code":400,"message":"Invalid parameters"}}`
	providertest.AssertRuntimeCode(t, run(), "invalid_input")

	status, body = http.StatusInternalServerError, `{"message":"boom"}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")
}

func TestArcgisOnlineCredentialAndActionErrors(t *testing.T) {
	t.Parallel()

	executor := newArcgisOnlineTestExecutor(t, func(http.ResponseWriter, *http.Request) {})
	for name, credentials := range map[string]string{
		"missing":   "",
		"bad json":  "not-json",
		"blank key": `{"apiKey":"  "}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "arcgis_online.suggest",
			Credentials: credentials,
			Input:       map[string]any{"text": "Berlin"},
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "arcgis_online.unknown",
		Credentials: arcgisOnlineTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
