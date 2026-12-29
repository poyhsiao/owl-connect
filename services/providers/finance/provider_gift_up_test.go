package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func giftUpTestExecutor(t *testing.T, handler http.HandlerFunc) *giftUpExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGiftupExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGiftupActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gift-secret"}`

	t.Run("company and lists", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := giftUpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			if r.Header.Get("Authorization") != "Bearer gift-secret" {
				t.Errorf("auth = %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"id":"co1","name":"Acme","giftCards":[],"items":[],"orders":[],"locations":[],"promotions":[],"transactions":[]}`))
		})
		for _, tc := range []struct{ action, path string }{
			{"gift_up.get_company", "/company"},
			{"gift_up.list_gift_cards", "/gift-cards"},
			{"gift_up.list_items", "/items"},
			{"gift_up.list_orders", "/orders"},
			{"gift_up.list_locations", "/locations"},
			{"gift_up.list_promotions", "/promotions"},
			{"gift_up.list_report_transactions", "/reports/transactions"},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: map[string]any{},
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if !seen[tc.path] {
				t.Fatalf("%s did not call %s", tc.action, tc.path)
			}
		}
	})

	t.Run("single resource actions escape path", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := giftUpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.EscapedPath()] = true
			_, _ = w.Write([]byte(`{"id":"x","code":"C/1"}`))
		})
		for _, tc := range []struct {
			action, path string
			input        map[string]any
		}{
			{"gift_up.get_gift_card", "/gift-cards/C%2F1", map[string]any{"code": "C/1"}},
			{"gift_up.get_item", "/items/a%2Fb", map[string]any{"id": "a/b"}},
			{"gift_up.get_order", "/orders/o%2F1", map[string]any{"id": "o/1"}},
			{"gift_up.get_report_transaction", "/reports/transactions/t%2F1", map[string]any{"id": "t/1"}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if !seen[tc.path] {
				t.Fatalf("%s did not call %s (seen %v)", tc.action, tc.path, seen)
			}
		}
	})

	t.Run("gift card operations", func(t *testing.T) {
		t.Parallel()
		seen := map[string]string{}
		executor := giftUpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = r.Method
			_, _ = w.Write([]byte(`{"success":true,"transactionId":"tx1"}`))
		})
		for _, tc := range []struct {
			action, path string
			input        map[string]any
		}{
			{"gift_up.reactivate_gift_card", "/gift-cards/C1/reactivate", map[string]any{"code": "C1"}},
			{"gift_up.void_gift_card", "/gift-cards/C1/void", map[string]any{"code": "C1"}},
			{"gift_up.top_up_gift_card", "/gift-cards/C1/top-up", map[string]any{"code": "C1", "amount": 25}},
			{"gift_up.redeem_gift_card", "/gift-cards/C1/redeem", map[string]any{"code": "C1", "amount": 10}},
			{"gift_up.redeem_gift_card_in_full", "/gift-cards/C1/redeem-in-full", map[string]any{"code": "C1"}},
			{"gift_up.undo_gift_card_redemption", "/gift-cards/C1/undo-redemption", map[string]any{"code": "C1", "transactionId": "tx1"}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if seen[tc.path] != http.MethodPost {
				t.Fatalf("%s did not POST %s (seen %v)", tc.action, tc.path, seen)
			}
		}
	})
}

func TestGiftupErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gift-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGiftupExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"gift_up.get_gift_card", map[string]any{}},
			{"gift_up.redeem_gift_card", map[string]any{}},
			{"gift_up.undo_gift_card_redemption", map[string]any{"code": "C1"}},
			{"gift_up.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "gift_up.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGiftupExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "gift_up.get_company", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := giftUpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"slow down gift-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gift_up.get_company", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "gift-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := giftUpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gift_up.get_company", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
