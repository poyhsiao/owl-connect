package services

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestCaptainBiActions(t *testing.T) {
	t.Parallel()
	apiStatus := http.StatusOK
	tokenCode := float64(200)
	var lastPath, lastQuery, lastChannel, lastAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.RawQuery
		lastAuth = r.Header.Get("authorization")
		if r.URL.Path == "/oauth2/token" {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("token multipart: %v", err)
			}
			if r.FormValue("grant_type") != "client_credentials" || r.FormValue("client_id") != "id" || r.FormValue("scope") != "all" {
				t.Errorf("token form = %v", r.MultipartForm.Value)
			}
			if tokenCode != 200 {
				_, _ = io.WriteString(w, `{"code":`+strconv.FormatFloat(tokenCode, 'f', -1, 64)+`,"msg":"bad app"}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":200,"access_token":"token"}`)
			return
		}
		lastChannel = r.Header.Get("OpenChannelId")
		if apiStatus != http.StatusOK {
			w.WriteHeader(apiStatus)
			_, _ = io.WriteString(w, `{"msg":"denied"}`)
			return
		}
		switch r.URL.Path {
		case "/v1/open_user/get_channel_list":
			_, _ = io.WriteString(w, `{"code":200,"data":[{"id":1,"title":"Store"}],"max_result":100,"msg":"ok"}`)
		case "/v1/open_goods/get_goods_list":
			_, _ = io.WriteString(w, `{"code":200,"data":[{"id":2,"sku":"S"}],"max_result":2}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &captainBiExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{
		ActionID:    "captainbi.list_stores",
		Input:       map[string]any{"page": float64(2), "rows": float64(10), "startModifiedTime": float64(1000), "endModifiedTime": float64(2000)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list stores: %v", err)
	}
	if lastPath != "/v1/open_user/get_channel_list" {
		t.Fatalf("path = %q", lastPath)
	}
	if lastQuery != "end_modified_time=2000&page=2&rows=10&start_modified_time=1000" {
		t.Fatalf("query = %q", lastQuery)
	}
	if lastAuth != "Bearer token" {
		t.Fatalf("authorization = %q", lastAuth)
	}
	stores := out.(map[string]any)["stores"].([]any)
	if stores[0].(map[string]any)["name"] != "Store" || out.(map[string]any)["hasMore"] != true {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "captainbi.list_products", Input: map[string]any{"openChannelId": "channel-1"}, Credentials: credentials}); err != nil {
		t.Fatalf("list products: %v", err)
	}
	if lastChannel != "channel-1" {
		t.Fatalf("open channel = %q", lastChannel)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "captainbi.list_products", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(ctx, ExecuteRequest{
		ActionID:    "captainbi.get_store_profit_report",
		Input:       map[string]any{"period": "month", "accountingBasis": "order", "reportDate": "20260101", "openChannelId": "channel-1"},
		Credentials: credentials,
	})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(ctx, ExecuteRequest{
		ActionID:    "captainbi.list_stores",
		Input:       map[string]any{"startModifiedTime": float64(3000), "endModifiedTime": float64(2000)},
		Credentials: credentials,
	})
	assertRuntimeCode(t, err, "invalid_input")

	apiStatus = http.StatusUnauthorized
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "captainbi.list_stores", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "provider_error")

	apiStatus = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "captainbi.list_stores", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "rate_limited")
}

func TestCaptainBiIdentityAndProxy(t *testing.T) {
	t.Parallel()
	tokenCode := float64(200)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tokenCode != 200 {
			_, _ = io.WriteString(w, `{"code":`+strconv.FormatFloat(tokenCode, 'f', -1, 64)+`,"msg":"bad app"}`)
			return
		}
		_, _ = io.WriteString(w, `{"code":200,"access_token":"token"}`)
	}))
	t.Cleanup(server.Close)
	executor := &captainBiExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"clientId":"id","clientSecret":"secret"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	tokenCode = 100904
	_, err = executor.QueryIdentity(context.Background(), credentials)
	assertRuntimeCode(t, err, "rate_limited")

	tokenCode = 100902
	_, err = executor.QueryIdentity(context.Background(), credentials)
	assertRuntimeCode(t, err, "connection_credential_invalid")

	proxy := newCaptainBiProxy()
	_, err = proxy.Proxy(context.Background(), ProxyRequest{Service: "captainbi", Method: http.MethodPost, Path: "/v1/open_user/get_channel_list"})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = proxy.Proxy(context.Background(), ProxyRequest{Service: "captainbi", Method: http.MethodGet, Path: "/v1/unknown"})
	assertRuntimeCode(t, err, "invalid_input")
}
