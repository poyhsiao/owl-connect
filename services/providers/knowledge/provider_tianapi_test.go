package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tianapiTestCredentials = `{"apiKey":"tianapi-secret"}`

func newTianapiTestExecutor(t *testing.T, handler http.HandlerFunc) *tianapiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTianapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTianapiActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "tianapi.get_account_usage", input: map[string]any{"apiId": "96"}, wantPath: "/userinfo/index", wantQuery: map[string]string{"apiid": "96"}},
		{action: "tianapi.list_weibo_trending", wantPath: "/weibohot/index"},
		{action: "tianapi.list_baidu_trending", wantPath: "/nethot/index"},
		{action: "tianapi.get_daily_horoscope", input: map[string]any{"sign": "aries", "date": "2026-01-01"}, wantPath: "/star/index", wantQuery: map[string]string{"astro": "aries", "date": "2026-01-01"}},
		{action: "tianapi.get_zodiac_compatibility", input: map[string]any{"animal": "鼠", "otherAnimal": "牛"}, wantPath: "/zodiac/index", wantQuery: map[string]string{"me": "鼠", "he": "牛"}},
		{action: "tianapi.get_almanac", input: map[string]any{"date": "2026-01-01"}, wantPath: "/lunar/index", wantQuery: map[string]string{"date": "2026-01-01", "type": "0"}},
		{action: "tianapi.get_birthday_personality", input: map[string]any{"month": float64(2), "day": float64(28)}, wantPath: "/dob/index", wantQuery: map[string]string{"m": "2", "d": "28"}},
		{action: "tianapi.search_dream_interpretations", input: map[string]any{"keyword": "fly"}, wantPath: "/dream/index", wantQuery: map[string]string{"word": "fly", "num": "10", "page": "1"}},
		{action: "tianapi.query_holidays", input: map[string]any{"date": "2026-01-01"}, wantPath: "/jiejiari/index", wantQuery: map[string]string{"date": "2026-01-01", "type": "0", "mode": "0"}},
		{action: "tianapi.list_zodiac_compatibilities", input: map[string]any{"animal": "鼠", "includeSelf": false}, wantPath: "/zodiac/index", wantQuery: map[string]string{"me": "鼠"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTianapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.URL.Query().Get("key"); got != "tianapi-secret" {
					t.Errorf("key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"code":200,"msg":"success","result":{"list":[{"name":"item"}]}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tianapiTestCredentials, Input: tc.input,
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

func TestTianapiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTianapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":190,"msg":"tianapi-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tianapi.list_weibo_trending", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tianapi.get_zodiac_compatibility", Credentials: tianapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tianapi.get_constellation_compatibility", Credentials: tianapiTestCredentials, Input: map[string]any{"sign": "aries", "compareWithAll": true, "otherSign": "leo"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tianapi.list_weibo_trending", Credentials: tianapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tianapi-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tianapi.unknown", Credentials: tianapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
