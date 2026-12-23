package productivity

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const seventeenTrackTestCredentials = `{"apiKey":"test-key"}`

func new17TrackTestExecutor(t *testing.T, handler http.HandlerFunc) *seventeenTrackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := New17TrackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func Test17TrackActions(t *testing.T) {
	t.Parallel()

	var gotToken string
	executor := new17TrackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("17token")
		switch r.URL.Path {
		case "/register":
			_, _ = w.Write([]byte(`{"code":0,"data":{"accepted":[{"number":"AB123"}],"rejected":[{"number":"bad","error":{"code":-1}}]}}`))
		case "/gettracklist":
			_, _ = w.Write([]byte(`{"code":0,"data":{"accepted":[{"number":"AB123"}]},"page":{"data_total":1,"page_total":1,"page_no":0,"page_size":10}}`))
		case "/getquota":
			_, _ = w.Write([]byte(`{"code":0,"data":{"quota_total":100,"quota_used":10,"quota_remain":90,"today_used":1,"max_track_daily":0,"free_email_quota":5,"free_email_quota_used":2}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "17track.register_trackings",
		Input:       map[string]any{"trackings": []any{map[string]any{"number": "AB123"}}},
		Credentials: seventeenTrackTestCredentials,
	})
	if err != nil {
		t.Fatalf("register_trackings: %v", err)
	}
	batch := out.(map[string]any)
	if len(batch["accepted"].([]any)) != 1 || len(batch["rejected"].([]any)) != 1 {
		t.Fatalf("batch = %#v", batch)
	}
	if gotToken != "test-key" {
		t.Fatalf("17token = %q", gotToken)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "17track.list_trackings",
		Input:       map[string]any{"tracking_numbers": []any{"AB123", "CD456"}, "page_no": float64(0)},
		Credentials: seventeenTrackTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_trackings: %v", err)
	}
	list := out.(map[string]any)
	pagination := list["pagination"].(map[string]any)
	if pagination["totalItems"] != float64(1) || pagination["pageSize"] != float64(10) {
		t.Fatalf("pagination = %#v", pagination)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "17track.get_quota",
		Credentials: seventeenTrackTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_quota: %v", err)
	}
	quota := out.(map[string]any)
	if quota["remaining"] != float64(90) || quota["freeEmailQuotaUsed"] != float64(2) {
		t.Fatalf("quota = %#v", quota)
	}
}

func Test17TrackInvalidInput(t *testing.T) {
	t.Parallel()

	executor := new17TrackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "17track.register_trackings",
		Input:       map[string]any{"trackings": "AB123"},
		Credentials: seventeenTrackTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func Test17TrackUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := new17TrackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "17track.get_quota",
		Credentials: seventeenTrackTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	executor = new17TrackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"errors":[{"code":-18019907,"message":"quota exceeded"}]}}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "17track.get_quota",
		Credentials: seventeenTrackTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func Test17TrackCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := new17TrackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "17track.get_quota",
		Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "17track.unknown",
		Credentials: seventeenTrackTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
