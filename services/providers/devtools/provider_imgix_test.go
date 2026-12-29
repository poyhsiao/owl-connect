package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const imgixCredentials = `{"apiKey":"imgix-secret"}`

func newImgixTestExecutor(t *testing.T, handler http.HandlerFunc) *imgixExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewImgixExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestImgixActions(t *testing.T) {
	t.Parallel()

	var gotAuth, gotMethod, gotPath, gotQuery string
	var gotBody map[string]any
	executor := newImgixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotMethod = r.Header.Get("authorization"), r.Method
		gotPath, gotQuery = r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		}
		switch {
		case gotPath == "/sources" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":"s1"}],"meta":{"total":1},"jsonapi":{"version":"1.0"}}`)
		case gotPath == "/sources/s%2F1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":{"id":"s/1","type":"sources"},"meta":null}`)
		case gotPath == "/sources/s1" && r.Method == http.MethodPatch:
			_, _ = io.WriteString(w, `{"data":{"id":"s1","attributes":{"name":"new"}}}`)
		case gotPath == "/purges":
			_, _ = io.WriteString(w, `{"data":{"id":"p1"},"jsonapi":{"version":"1.0"}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	sources, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "imgix.list_sources",
		Input:       map[string]any{"pageSize": float64(10), "filterEnabled": true, "filterDeploymentType": "s3"},
		Credentials: imgixCredentials,
	})
	if err != nil || gotAuth != "Bearer imgix-secret" {
		t.Fatalf("list_sources = %#v, auth=%q, %v", sources, gotAuth, err)
	}
	if gotQuery != "filter%5Bdeployment.type%5D=s3&filter%5Benabled%5D=true&page%5Bsize%5D=10" {
		t.Fatalf("query = %q", gotQuery)
	}
	if len(sources.(map[string]any)["sources"].([]any)) != 1 || sources.(map[string]any)["meta"] == nil {
		t.Fatalf("sources = %#v", sources)
	}

	source, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "imgix.get_source", Input: map[string]any{"sourceId": "s/1", "fieldsSources": "name"},
		Credentials: imgixCredentials,
	})
	if err != nil || gotPath != "/sources/s%2F1" || gotQuery != "fields%5Bsources%5D=name" ||
		source.(map[string]any)["source"].(map[string]any)["id"] != "s/1" {
		t.Fatalf("get_source = %#v, path=%q query=%q, %v", source, gotPath, gotQuery, err)
	}
	updated, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "imgix.update_source",
		Input:       map[string]any{"sourceId": "s1", "attributes": map[string]any{"name": "new"}},
		Credentials: imgixCredentials,
	})
	if err != nil || gotMethod != http.MethodPatch || gotBody["data"].(map[string]any)["id"] != "s1" ||
		updated.(map[string]any)["source"].(map[string]any)["id"] != "s1" {
		t.Fatalf("update_source = %#v, %s %#v, %v", updated, gotMethod, gotBody, err)
	}
	purge, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "imgix.purge_asset",
		Input:       map[string]any{"url": "https://assets.example.com/a.png", "sourceId": "s1", "subImage": true},
		Credentials: imgixCredentials,
	})
	if err != nil || gotMethod != http.MethodPost || purge.(map[string]any)["purge"].(map[string]any)["id"] != "p1" {
		t.Fatalf("purge_asset = %#v, %v", purge, err)
	}
	attributes := gotBody["data"].(map[string]any)["attributes"].(map[string]any)
	if attributes["sub_image"] != true || attributes["source_id"] != "s1" {
		t.Fatalf("purge attributes = %#v", attributes)
	}
}

func TestImgixInputValidation(t *testing.T) {
	t.Parallel()

	executor := newImgixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing sourceId", "imgix.get_source", map[string]any{}},
		{"update without sourceId", "imgix.update_source", map[string]any{"attributes": map[string]any{"name": "x"}}},
		{"update without attributes", "imgix.update_source", map[string]any{"sourceId": "s1"}},
		{"purge without url", "imgix.purge_asset", map[string]any{}},
		{"bad deployment type", "imgix.list_sources", map[string]any{"filterDeploymentType": "ftp"}},
		{"pageSize below min", "imgix.list_sources", map[string]any{"pageSize": float64(0)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: imgixCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestImgixCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newImgixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "imgix.list_sources", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"errors":[{"detail":"slow imgix-secret"}]}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"detail":"bad imgix-secret"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"errors":[{"title":"invalid"}]}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newImgixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "imgix.list_sources", Input: map[string]any{}, Credentials: imgixCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "imgix-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestImgixUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewImgixExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "imgix.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
