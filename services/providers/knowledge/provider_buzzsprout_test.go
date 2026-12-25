package knowledge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func buzzsproutTestExecutor(t *testing.T, handler http.HandlerFunc) *buzzsproutExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBuzzsproutExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func buzzsproutExecute(t *testing.T, executor *buzzsproutExecutor, action string, input map[string]any) (any, error) {
	t.Helper()

	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "buzzsprout." + action,
		Input:       input,
		Credentials: `{"apiKey":"secret"}`,
	})
}

func TestBuzzsproutExecutorReads(t *testing.T) {
	t.Parallel()

	const podcast = `{"id":1,"title":"Cast","author":"A","description":null,"website_address":"https://x","website_url":"https://y",` +
		`"contact_email":"a@b.c","keywords":"k","explicit":true,"main_category":"M","sub_category":"S",` +
		`"main_category2":null,"sub_category2":null,"main_category3":null,"sub_category3":null,` +
		`"language":"en","timezone":"UTC","artwork_url":"https://art","background_url":null,"rss_url":"https://rss","extra":"raw"}`
	const episode = `{"id":2,"title":"Ep","audio_url":"https://a","artwork_url":null,"description":"d","artist":"ar",` +
		`"tags":"t","published_at":"2024-01-01T00:00:00Z","duration":-1,"guid":null,"custom_url":"c",` +
		`"episode_number":3,"season_number":1,"episode_type":"full","explicit":false,"private":true,"total_plays":5}`

	var paths []string
	var authorization string
	executor := buzzsproutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		authorization = r.Header.Get("Authorization")
		switch {
		case r.URL.Path == "/podcasts":
			_, _ = io.WriteString(w, "["+podcast+"]")
		case r.URL.Path == "/podcasts/1":
			_, _ = io.WriteString(w, podcast)
		case r.URL.Path == "/1/episodes":
			_, _ = io.WriteString(w, "["+episode+"]")
		case r.URL.Path == "/1/episodes/2":
			_, _ = io.WriteString(w, episode)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := buzzsproutExecute(t, executor, "list_podcasts", map[string]any{})
	if err != nil {
		t.Fatalf("list_podcasts: %v", err)
	}
	podcasts := out.(map[string]any)["podcasts"].([]any)
	podcastOut := podcasts[0].(map[string]any)
	if podcastOut["id"] != float64(1) || podcastOut["title"] != "Cast" || podcastOut["explicit"] != true {
		t.Fatalf("podcast = %#v", podcastOut)
	}
	if podcastOut["backgroundUrl"] != nil || podcastOut["author"] != "A" {
		t.Fatalf("podcast nullable fields = %#v", podcastOut)
	}
	if podcastOut["raw"].(map[string]any)["extra"] != "raw" {
		t.Fatalf("podcast raw = %#v", podcastOut["raw"])
	}

	if _, err := buzzsproutExecute(t, executor, "get_podcast", map[string]any{"podcastId": 1}); err != nil {
		t.Fatalf("get_podcast: %v", err)
	}

	out, err = buzzsproutExecute(t, executor, "list_episodes", map[string]any{"podcastId": 1})
	if err != nil {
		t.Fatalf("list_episodes: %v", err)
	}
	episodeOut := out.(map[string]any)["episodes"].([]any)[0].(map[string]any)
	if episodeOut["duration"] != float64(-1) || episodeOut["episodeNumber"] != float64(3) || episodeOut["private"] != true {
		t.Fatalf("episode = %#v", episodeOut)
	}
	if episodeOut["totalPlays"] != float64(5) || episodeOut["guid"] != nil {
		t.Fatalf("episode numbers = %#v", episodeOut)
	}

	if _, err := buzzsproutExecute(t, executor, "get_episode", map[string]any{"podcastId": 1, "episodeId": 2}); err != nil {
		t.Fatalf("get_episode: %v", err)
	}
	if authorization != "Token token=secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	want := []string{"/podcasts", "/podcasts/1", "/1/episodes", "/1/episodes/2"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
}

func TestBuzzsproutExecutorWrites(t *testing.T) {
	t.Parallel()

	const podcast = `{"id":1,"title":"Cast","explicit":false}`
	const episode = `{"id":2,"title":"Ep","explicit":false,"private":false}`
	var methods []string
	var bodies []map[string]any
	executor := buzzsproutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		bodies = append(bodies, body)
		switch r.URL.Path {
		case "/podcasts/1":
			_, _ = io.WriteString(w, podcast)
		case "/1/episodes":
			_, _ = io.WriteString(w, episode)
		case "/1/episodes/2":
			_, _ = io.WriteString(w, episode)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	if _, err := buzzsproutExecute(t, executor, "update_podcast", map[string]any{
		"podcastId": 1, "title": "T", "category": nil, "websiteAddress": "https://x", "explicit": true,
	}); err != nil {
		t.Fatalf("update_podcast: %v", err)
	}
	if _, err := buzzsproutExecute(t, executor, "create_episode", map[string]any{
		"podcastId": 1, "title": "T", "publishedAt": "2024-01-01T00:00:00Z", "seasonNumber": 2, "episodeType": "bonus",
	}); err != nil {
		t.Fatalf("create_episode: %v", err)
	}
	if _, err := buzzsproutExecute(t, executor, "update_episode", map[string]any{
		"podcastId": 1, "episodeId": 2, "title": "T2", "private": false, "customUrl": "slug",
	}); err != nil {
		t.Fatalf("update_episode: %v", err)
	}

	if strings.Join(methods, ",") != "PATCH,POST,PATCH" {
		t.Fatalf("methods = %v", methods)
	}
	for name, want := range map[string]any{
		"title": "T", "category": nil, "website_address": "https://x", "explicit": true,
	} {
		if got := bodies[0][name]; got != want {
			t.Errorf("update_podcast body %s = %#v, want %#v", name, got, want)
		}
	}
	if _, ok := bodies[0]["description"]; ok {
		t.Errorf("update_podcast sent an absent field: %#v", bodies[0])
	}
	for name, want := range map[string]any{
		"title": "T", "published_at": "2024-01-01T00:00:00Z", "season_number": float64(2), "episode_type": "bonus",
	} {
		if got := bodies[1][name]; got != want {
			t.Errorf("create_episode body %s = %#v, want %#v", name, got, want)
		}
	}
	if bodies[2]["private"] != false || bodies[2]["custom_url"] != "slug" {
		t.Errorf("update_episode body = %#v", bodies[2])
	}
}

func TestBuzzsproutExecutorDownloads(t *testing.T) {
	t.Parallel()

	var queries []url.Values
	executor := buzzsproutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		switch r.URL.Path {
		case "/1/downloads":
			_, _ = io.WriteString(w, `[{"episode_id":2,"total":7}]`)
		case "/1/2/downloads":
			_, _ = io.WriteString(w, `{"episodes":[{"id":2,"downloads":[`+
				`{"app":"A","device":"D","device_type":"mobile","country_code":"US","region":null,"city":"X","continent":"NA","media_type":"audio"}]}],`+
				`"pagination":{"page":1,"per_page":50,"has_more":true,"next_page":2}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := buzzsproutExecute(t, executor, "list_podcast_downloads", map[string]any{"podcastId": 1, "date": "2024-01-01"})
	if err != nil {
		t.Fatalf("list_podcast_downloads: %v", err)
	}
	download := out.(map[string]any)["downloads"].([]any)[0].(map[string]any)
	if download["episodeId"] != float64(2) || download["total"] != float64(7) {
		t.Fatalf("podcast download = %#v", download)
	}
	if queries[0].Get("date") != "2024-01-01" {
		t.Fatalf("podcast download query = %v", queries[0])
	}

	out, err = buzzsproutExecute(t, executor, "list_episode_downloads", map[string]any{
		"podcastId": 1, "episodeId": 2, "date": "2024-01-02", "page": 3, "perPage": 10,
	})
	if err != nil {
		t.Fatalf("list_episode_downloads: %v", err)
	}
	result := out.(map[string]any)
	if result["episodeId"] != float64(2) || result["page"] != float64(1) || result["perPage"] != float64(50) ||
		result["hasMore"] != true || result["nextPage"] != float64(2) {
		t.Fatalf("episode downloads = %#v", result)
	}
	detail := result["downloads"].([]any)[0].(map[string]any)
	if detail["deviceType"] != "mobile" || detail["region"] != nil || detail["mediaType"] != "audio" {
		t.Fatalf("download detail = %#v", detail)
	}
	if queries[1].Get("page") != "3" || queries[1].Get("per_page") != "10" || queries[1].Get("date") != "2024-01-02" {
		t.Fatalf("episode download query = %v", queries[1])
	}
}

func TestBuzzsproutExecutorInvalidInput(t *testing.T) {
	t.Parallel()

	executor := buzzsproutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for name, run := range map[string]func() error{
		"missing podcast id": func() error {
			_, err := buzzsproutExecute(t, executor, "get_podcast", map[string]any{})

			return err
		},
		"zero episode id": func() error {
			_, err := buzzsproutExecute(t, executor, "get_episode", map[string]any{"podcastId": 1, "episodeId": 0})

			return err
		},
		"non integer id": func() error {
			_, err := buzzsproutExecute(t, executor, "list_episodes", map[string]any{"podcastId": 1.5})

			return err
		},
		"missing episode title": func() error {
			_, err := buzzsproutExecute(t, executor, "create_episode", map[string]any{"podcastId": 1})

			return err
		},
		"missing episode downloads date": func() error {
			_, err := buzzsproutExecute(t, executor, "list_episode_downloads", map[string]any{"podcastId": 1, "episodeId": 2})

			return err
		},
		"unknown action": func() error {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "buzzsprout.unknown",
				Credentials: `{"apiKey":"secret"}`,
			})

			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := run()
			if name == "unknown action" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")

				return
			}
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestBuzzsproutExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `plain failure`, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := buzzsproutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := buzzsproutExecute(t, executor, "list_podcasts", map[string]any{})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestBuzzsproutExecutorResponseErrors(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"invalid json":       `not json`,
		"not array":          `{}`,
		"missing title":      `[{"id":1,"explicit":false}]`,
		"invalid explicit":   `[{"id":1,"title":"T","explicit":"yes"}]`,
		"invalid id":         `[{"id":0,"title":"T","explicit":false}]`,
		"empty downloads":    `{"episodes":[],"pagination":{}}`,
		"missing pagination": `{"episodes":[{"id":2,"downloads":[]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := buzzsproutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})
			action := "list_podcasts"
			input := map[string]any{}
			if strings.Contains(name, "downloads") || strings.Contains(name, "pagination") {
				action = "list_episode_downloads"
				input = map[string]any{"podcastId": 1, "episodeId": 2, "date": "2024-01-02"}
			}
			_, err := buzzsproutExecute(t, executor, action, input)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestBuzzsproutExecutorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := buzzsproutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "buzzsprout.list_podcasts",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
