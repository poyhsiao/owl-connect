package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const linkfoxTestCredentials = `{"apiKey":"lfx-secret"}`

func newLinkfoxTestExecutor(t *testing.T, handler http.HandlerFunc) *linkfoxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLinkfoxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLinkfoxAllActionsResolve(t *testing.T) {
	t.Parallel()

	if len(linkfoxActionSpecs)+4 != 147 {
		t.Fatalf("resolved %d actions, want 147", len(linkfoxActionSpecs)+4)
	}
}

func TestLinkfoxActions(t *testing.T) {
	t.Parallel()

	executor := newLinkfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "lfx-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch r.URL.Path {
		case "/account/currentByAPI":
			_, _ = io.WriteString(w, `{"errcode":200,"id":"acct-1","nickName":"Shop","verified":true}`)
		case "/amazon/alexaSearch":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["prompts"] != "shoe" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"code":200,"report":"ok","taskId":"t1"}`)
		case "/mercado/productSelection":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["toolName"] != "itemInfo" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"errcode":200,"data":{"id":"MLM1"}}`)
		case "/ruiguan/copyrightDetection":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["enableRadar"] != true || body["topNumber"] != float64(100) {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"errcode":200,"riskLevel":"low","data":[]}`)
		case "/spApi/developerProxy":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["path"] == "orders/2026-01-01/orders" {
				_, _ = io.WriteString(w, `{"errcode":200,"body":{"orders":[{"id":"o1"}]}}`)
			} else {
				_, _ = io.WriteString(w, `{"errcode":200,"body":{"reportId":"rep-1","processingStatus":"DONE","url":"https://example.com/report.csv"}}`)
			}
		case "/amazonAds/developerProxy":
			_, _ = io.WriteString(w, `{"errcode":200,"body":{"campaigns":[{"id":"c1"}]}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{
		"linkfox.get_current_account", "linkfox.ask_amazon_alexa", "linkfox.get_mercado_item",
		"linkfox.check_copyright_risk", "linkfox.search_amazon_store_orders",
		"linkfox.get_amazon_store_report", "linkfox.list_sp_campaigns", "linkfox.get_amazon_ads_report",
	} {
		input := map[string]any{}
		switch action {
		case "linkfox.ask_amazon_alexa":
			input["prompts"] = "shoe"
		case "linkfox.get_mercado_item":
			input["siteId"] = "MLM"
			input["itemId"] = "MLM1"
		case "linkfox.check_copyright_risk":
			input["imageUrl"] = "https://example.com/a.png"
		case "linkfox.search_amazon_store_orders":
			input["createdAfter"] = "2026-01-01T00:00:00Z"
		case "linkfox.get_amazon_store_report":
			input["reportId"] = "rep-1"
		case "linkfox.get_amazon_ads_report":
			input["reportId"] = "rep-1"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: linkfoxTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLinkfoxInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLinkfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"errcode":500,"message":"lfx-secret leaked"}`)
	})

	for _, req := range []contract.ExecuteRequest{
		{ActionID: "linkfox.search_amazon_by_image", Input: map[string]any{"deliveryZip": "12345", "countryOrAreaCode": "US"}, Credentials: linkfoxTestCredentials},
		{ActionID: "linkfox.search_1688_products", Credentials: linkfoxTestCredentials},
		{ActionID: "linkfox.search_amazon_store_orders", Input: map[string]any{}, Credentials: linkfoxTestCredentials},
		{ActionID: "linkfox.get_amazon_ads_report", Credentials: linkfoxTestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "linkfox.get_current_account", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "linkfox.get_current_account", Credentials: linkfoxTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lfx-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
