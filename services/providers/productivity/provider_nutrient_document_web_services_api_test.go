package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const nutrientTestCredentials = `{"apiKey":"nutrient-secret"}`

func newNutrientTestExecutor(t *testing.T, handler http.HandlerFunc) *nutrientExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNutrientExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNutrientActions(t *testing.T) {
	t.Parallel()

	executor := newNutrientTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer nutrient-secret" {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/account/info":
			_, _ = w.Write([]byte(`{"signedIn":true,"subscriptionType":"paid","usage":{"totalCredits":100,"usedCredits":12}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/analyze_build":
			var got map[string]any
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if got["parts"] == nil {
				t.Errorf("analyze_build body = %#v", got)
			}
			_, _ = w.Write([]byte(`{"cost":2,"required_features":{"ocr":{"unit_cost":0.5,"unit_type":"page","units":4,"cost":2,"usage":["OCR"]}}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/tokens":
			var got map[string]any
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if got["expirationTime"] != float64(60) {
				t.Errorf("token body = %#v", got)
			}
			_, _ = w.Write([]byte(`{"id":"tok1","accessToken":"short-lived"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/tokens":
			var got map[string]any
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if got["id"] != "tok1" {
				t.Errorf("delete token body = %#v", got)
			}
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	account, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nutrient_document_web_services_api.get_account_info",
		Credentials: nutrientTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account_info: %v", err)
	}
	accountBody := account.(map[string]any)["account"].(map[string]any)
	if accountBody["subscriptionType"] != "paid" {
		t.Fatalf("account = %#v", accountBody)
	}

	analysis, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nutrient_document_web_services_api.analyze_build",
		Credentials: nutrientTestCredentials,
		Input:       map[string]any{"instructions": map[string]any{"parts": []any{}}},
	})
	if err != nil {
		t.Fatalf("analyze_build: %v", err)
	}
	if analysis.(map[string]any)["cost"] != float64(2) {
		t.Fatalf("analysis = %#v", analysis)
	}

	token, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nutrient_document_web_services_api.create_auth_token",
		Credentials: nutrientTestCredentials,
		Input:       map[string]any{"expirationTime": 60, "allowedOperations": []any{"GET"}},
	})
	if err != nil {
		t.Fatalf("create_auth_token: %v", err)
	}
	if token.(map[string]any)["accessToken"] != "short-lived" {
		t.Fatalf("token = %#v", token)
	}

	deleted, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nutrient_document_web_services_api.delete_auth_token",
		Credentials: nutrientTestCredentials,
		Input:       map[string]any{"tokenId": "tok1"},
	})
	if err != nil {
		t.Fatalf("delete_auth_token: %v", err)
	}
	if deleted.(map[string]any)["success"] != true {
		t.Fatalf("deleted = %#v", deleted)
	}
}

func TestNutrientValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNutrientTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"details":"nutrient-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"nutrient_document_web_services_api.analyze_build", nil},
		{"nutrient_document_web_services_api.analyze_build", map[string]any{"instructions": "not an object"}},
		{"nutrient_document_web_services_api.delete_auth_token", nil},
		{"nutrient_document_web_services_api.create_auth_token", map[string]any{"expirationTime": 0}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: nutrientTestCredentials,
			Input:       tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nutrient_document_web_services_api.unknown",
		Credentials: nutrientTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nutrient_document_web_services_api.get_account_info",
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nutrient_document_web_services_api.get_account_info",
		Credentials: nutrientTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "nutrient-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
