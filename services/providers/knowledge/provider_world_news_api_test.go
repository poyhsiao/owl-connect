package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const worldNewsAPITestCredentials = `{"apiKey":"worldnews-secret"}`

func newWorldNewsAPITestExecutor(t *testing.T, handler http.HandlerFunc) *worldNewsAPIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWorldNewsApiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWorldNewsAPIActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotKey, gotQuery string
	executor := newWorldNewsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey, gotQuery = r.URL.Path, r.Header.Get("x-api-key"), r.URL.RawQuery
		_, _ = w.Write([]byte(`{"news":[{"id":1}],"ok":true}`))
	})

	checks := []struct {
		action, path, query string
		input               map[string]any
	}{
		{"world_news_api.search_news", "/search-news", "min-sentiment=0.2&source-countries=us",
			map[string]any{"sourceCountries": "us", "minSentiment": 0.2}},
		{"world_news_api.get_top_news", "/top-news", "source-country=us&language=en",
			map[string]any{"sourceCountry": "us", "language": "en"}},
		{"world_news_api.retrieve_news", "/retrieve-news", "ids=1%2C2%2C3",
			map[string]any{"ids": []any{float64(1), float64(2), float64(3)}}},
		{"world_news_api.search_news_sources", "/search-news-sources", "source-country=us",
			map[string]any{"sourceCountry": "us"}},
		{"world_news_api.get_geo_coordinates", "/geo-coordinates", "location=Taipei&language=en",
			map[string]any{"location": "Taipei", "language": "en"}},
	}
	for _, check := range checks {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: check.action, Input: check.input, Credentials: worldNewsAPITestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", check.action, err)
		}
		wantQuery, err := url.ParseQuery(check.query)
		if err != nil {
			t.Fatal(err)
		}
		gotParsed, err := url.ParseQuery(gotQuery)
		if err != nil {
			t.Fatal(err)
		}
		if gotPath != check.path || gotKey != "worldnews-secret" || !reflect.DeepEqual(wantQuery, gotParsed) {
			t.Fatalf("%s: path=%s key=%s query=%s", check.action, gotPath, gotKey, gotQuery)
		}
	}
}

func TestWorldNewsAPIValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWorldNewsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid key worldnews-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "world_news_api.search_news", Credentials: worldNewsAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "world_news_api.search_news_sources", Credentials: worldNewsAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "world_news_api.get_top_news", Credentials: worldNewsAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "world_news_api.get_geo_coordinates", Credentials: worldNewsAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "world_news_api.retrieve_news", Input: map[string]any{"ids": []any{"bad"}},
		Credentials: worldNewsAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "world_news_api.search_news", Input: map[string]any{"text": "AI"},
		Credentials: worldNewsAPITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "worldnews-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "world_news_api.search_news", Input: map[string]any{"text": "AI"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "world_news_api.unknown", Credentials: worldNewsAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
