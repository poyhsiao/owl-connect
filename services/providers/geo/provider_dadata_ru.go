package geo

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dadataRUDefaultBaseURL = "https://suggestions.dadata.ru/suggestions/api/4_1/rs"

type dadataRUExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDadataRUExecutor() *dadataRUExecutor {
	return &dadataRUExecutor{client: http.DefaultClient, baseURL: dadataRUDefaultBaseURL}
}

func (e *dadataRUExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	switch req.ActionID {
	case "dadata_ru.suggest_address":
		path = "/suggest/address"
	case "dadata_ru.suggest_party":
		path = "/suggest/party"
	case "dadata_ru.suggest_bank":
		path = "/suggest/bank"
	case "dadata_ru.suggest_fio":
		path = "/suggest/fio"
	case "dadata_ru.suggest_email":
		path = "/suggest/email"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	query, err := providers.ProviderInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"query": query}
	if count, ok, err := providers.ProviderOptionalInt(req.Input, "count"); err != nil {
		return nil, err
	} else if ok {
		if count < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "count must be a positive integer.")
		}
		body["count"] = count
	}
	if req.ActionID == "dadata_ru.suggest_address" {
		if language, ok := req.Input["language"].(string); ok && language != "" {
			if language != "ru" && language != "en" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "language must be ru or en.")
			}
			body["language"] = language
		}
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DaData.ru", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "DaData.ru returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(dadataRUErrorMessage(payload, status), secret))
	}
	return payload, nil
}

func dadataRUErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "reason", "error", "detail"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return fmt.Sprintf("DaData.ru request failed with status %d", status)
}
