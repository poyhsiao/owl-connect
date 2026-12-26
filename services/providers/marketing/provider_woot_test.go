package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wootTestCredentials = `{"apiKey":"woot-secret"}`

func newWootTestExecutor(t *testing.T, handler http.HandlerFunc) *wootExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWootExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWootActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotKey, gotQuery, gotBody string
	executor := newWootTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("x-api-key"), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		switch r.URL.Path {
		case "/feed/Featured":
			_, _ = w.Write([]byte(`{"items":[{"offerId":"o1","title":"Deal"}]}`))
		case "/getoffers":
			_, _ = w.Write([]byte(`[{"Id":"o1","Title":"Deal"},{"Id":"o2","Title":"Deal 2"}]`))
		case "/offers/o1":
			_, _ = w.Write([]byte(`{"Id":"o1","Title":"Deal"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woot.list_feed", Credentials: wootTestCredentials,
		Input: map[string]any{"feedName": "Featured", "page": float64(2)},
	})
	if err != nil {
		t.Fatalf("list_feed: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/feed/Featured" || gotKey != "woot-secret" ||
		gotQuery != "page=2" || out.(map[string]any)["feed"].(map[string]any)["items"] == nil {
		t.Fatalf("method=%s path=%s key=%s query=%s out=%#v", gotMethod, gotPath, gotKey, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woot.get_offers", Credentials: wootTestCredentials,
		Input: map[string]any{"offerIds": []any{"o1", "o2"}},
	})
	if err != nil {
		t.Fatalf("get_offers: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/getoffers" || gotBody != `["o1","o2"]` ||
		len(out.(map[string]any)["offers"].([]any)) != 2 {
		t.Fatalf("method=%s path=%s body=%s out=%#v", gotMethod, gotPath, gotBody, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woot.get_offer", Credentials: wootTestCredentials,
		Input: map[string]any{"offerId": "o1"},
	})
	if err != nil || gotPath != "/offers/o1" || out.(map[string]any)["offer"].(map[string]any)["Title"] != "Deal" {
		t.Fatalf("get_offer: err=%v path=%s out=%#v", err, gotPath, out)
	}
}

func TestWootValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWootTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid key woot-secret"}`))
	})

	for _, input := range []map[string]any{{}, {"feedName": " "}, {"page": float64(0)}} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "woot.list_feed", Input: input, Credentials: wootTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woot.get_offers", Input: map[string]any{"offerIds": []any{}}, Credentials: wootTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woot.get_offer", Input: map[string]any{"offerId": "o1"}, Credentials: wootTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "woot-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "woot.get_offer", Input: map[string]any{"offerId": "o1"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "woot.unknown", Credentials: wootTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
