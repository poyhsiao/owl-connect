package finance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const daffyDefaultBaseURL = "https://public.daffy.org/v1"

type daffyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDaffyExecutor() *daffyExecutor {
	return &daffyExecutor{client: http.DefaultClient, baseURL: daffyDefaultBaseURL}
}

func (e *daffyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	query := url.Values{}
	arrayResult := false
	listField := ""
	switch req.ActionID {
	case "daffy.get_current_user":
		path = "/users/me"
	case "daffy.get_user":
		username, err := daffySegment(req.Input, "username")
		if err != nil {
			return nil, err
		}
		path = "/users/" + providers.JSEncode(username)
	case "daffy.get_balance":
		path = "/users/me/balance"
	case "daffy.list_user_causes":
		userID, err := daffySegment(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		path, arrayResult = "/users/"+providers.JSEncode(userID)+"/causes", true
	case "daffy.search_nonprofits":
		path, listField = "/non_profits", "nonprofits"
		daffyOptionalQuery(query, req.Input, "query")
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "causeId"); err != nil {
			return nil, err
		} else if ok {
			query.Set("cause_id", strconv.Itoa(value))
		}
		if err := daffyPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "daffy.get_nonprofit":
		ein, err := daffySegment(req.Input, "ein")
		if err != nil {
			return nil, err
		}
		path = "/non_profits/" + providers.JSEncode(ein)
	case "daffy.list_contributions":
		path, listField = "/contributions", "contributions"
		if err := daffyPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "daffy.list_donations":
		path, listField = "/donations", "donations"
		if err := daffyPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "daffy.list_user_donations":
		userID, err := daffySegment(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		path, listField = "/users/"+providers.JSEncode(userID)+"/donations", "donations"
		if err := daffyPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "daffy.get_user_donation":
		userID, err := daffySegment(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		donationID, err := daffySegment(req.Input, "donationId")
		if err != nil {
			return nil, err
		}
		path = "/users/" + providers.JSEncode(userID) + "/donations/" + providers.JSEncode(donationID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Daffy", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path + daffyQuerySuffix(query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daffy returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(daffyErrorMessage(payload, status), secret))
	}

	if arrayResult {
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daffy response was not a JSON array")
		}
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daffy array response item was not an object")
			}
		}
		return map[string]any{"causes": items}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daffy response was not a JSON object")
	}
	if listField != "" {
		items, ok := record["items"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daffy list response missing items array")
		}
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daffy list response item was not an object")
			}
		}
		meta, _ := record["meta"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		return map[string]any{"meta": meta, listField: items}, nil
	}
	field := "user"
	switch req.ActionID {
	case "daffy.get_balance":
		field = "balance"
	case "daffy.get_nonprofit":
		field = "nonprofit"
	case "daffy.get_user_donation":
		field = "donation"
	}
	return map[string]any{field: record}, nil
}

func daffySegment(input map[string]any, name string) (string, error) {
	switch value := input[name].(type) {
	case float64:
		if value > 0 && value == float64(int(value)) {
			return strconv.Itoa(int(value)), nil
		}
	case string:
		if strings.TrimSpace(value) != "" && value != "." && value != ".." {
			return value, nil
		}
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
}

func daffyOptionalQuery(query url.Values, input map[string]any, fields ...string) {
	for _, field := range fields {
		if value, ok := input[field].(string); ok && strings.TrimSpace(value) != "" {
			query.Set(field, value)
		}
	}
}

func daffyPageQuery(query url.Values, input map[string]any) error {
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return err
	} else if ok {
		if value < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		query.Set("page", strconv.Itoa(value))
	}
	return nil
}

func daffyQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func daffyErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"error", "message", "detail"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	return fmt.Sprintf("Daffy request failed with status %d", status)
}
