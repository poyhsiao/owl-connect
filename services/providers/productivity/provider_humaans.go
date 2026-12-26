package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const humaansBaseURL = "https://app.humaans.io/api"

// humaansExecutor implements Humaans token, person and people listing actions.
type humaansExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHumaansExecutor() *humaansExecutor {
	return &humaansExecutor{client: http.DefaultClient, baseURL: humaansBaseURL}
}

func (e *humaansExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "humaans.get_token_info", "humaans.get_current_person", "humaans.list_people", "humaans.get_person":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Humaans", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path, query := "", url.Values{}
	switch req.ActionID {
	case "humaans.get_token_info":
		path = "/token-info"
	case "humaans.get_current_person":
		path = "/me"
	case "humaans.list_people":
		path = "/people"
		if err := humaansPeopleQuery(req.Input, query); err != nil {
			return nil, err
		}
	case "humaans.get_person":
		id, err := providers.ProviderInputString(req.Input, "personId")
		if err != nil {
			return nil, err
		}
		path = "/people/" + providers.JSEncode(id)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := humaansPayload(raw)
	if status < 200 || status >= 300 {
		mapped := status
		switch {
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			mapped = http.StatusBadGateway
		case req.ActionID == "humaans.get_person" && status == http.StatusNotFound:
		case req.ActionID == "humaans.list_people" && status == http.StatusUnprocessableEntity:
			mapped = http.StatusBadRequest
		case status != http.StatusTooManyRequests && status >= 400 && status < 500:
			mapped = http.StatusBadGateway
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(mapped, humaansMessage(payload)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Humaans returned an invalid JSON response.")
	}

	switch req.ActionID {
	case "humaans.get_token_info":
		scopes, ok := record["scopes"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Humaans returned invalid token scopes.")
		}
		return map[string]any{"scopes": scopes}, nil
	case "humaans.get_current_person", "humaans.get_person":
		return map[string]any{"person": record}, nil
	default:
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Humaans returned invalid people data.")
		}
		for _, field := range []string{"total", "limit", "skip"} {
			value, ok := record[field].(float64)
			if !ok || value < 0 || value != float64(int(value)) || (field == "limit" && value == 0) {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Humaans returned invalid %s pagination data.", field)
			}
		}
		return map[string]any{
			"total":  record["total"],
			"limit":  record["limit"],
			"skip":   record["skip"],
			"people": items,
		}, nil
	}
}

func humaansPeopleQuery(input map[string]any, query url.Values) error {
	for _, field := range []string{"firstName", "lastName", "preferredName", "spaceId", "status"} {
		if text := providers.ProviderOptionalString(input, field); text != "" {
			if field == "status" {
				switch text {
				case "all", "newHire", "active", "offboarded":
				default:
					return contract.Errorf(contract.ErrInvalidInput, "status must be all, newHire, active or offboarded.")
				}
			}
			query.Set(field, text)
		}
	}
	for _, field := range []string{"email", "personalEmail"} {
		if text := providers.ProviderOptionalString(input, field); text != "" {
			if !strings.Contains(text, "@") {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a valid email address.", field)
			}
			query.Set(field, text)
		}
	}
	if teamID := providers.ProviderOptionalString(input, "teamId"); teamID != "" {
		query.Set("teams", teamID)
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if limit < 1 || limit > 250 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be from 1 to 250.")
		}
		query.Set("$limit", strconv.Itoa(limit))
	}
	if skip, ok, err := providers.ProviderOptionalInt(input, "skip"); err != nil {
		return err
	} else if ok {
		if skip < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "skip must be at least 0.")
		}
		query.Set("$skip", strconv.Itoa(skip))
	}
	return nil
}

func humaansPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func humaansMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if text, ok := record["error"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	return ""
}
