package productivity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// businessmapExecutor implements the Businessmap workspace, board and card
// actions against the account-scoped REST API.
type businessmapExecutor struct {
	client *http.Client
	// baseURL overrides the account-derived API base; tests set it.
	baseURL string
}

func NewBusinessmapExecutor() *businessmapExecutor {
	return &businessmapExecutor{client: http.DefaultClient}
}

type businessmapCredential struct {
	APIKey     string `json:"apiKey"`
	AccountURL string `json:"accountUrl"`
}

func (e *businessmapExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "businessmap.list_workspaces",
		"businessmap.list_boards",
		"businessmap.get_board",
		"businessmap.create_board",
		"businessmap.update_board",
		"businessmap.list_cards",
		"businessmap.get_card",
		"businessmap.create_card",
		"businessmap.update_card",
		"businessmap.delete_card":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	apiKey, accountBase, err := readBusinessmapCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := accountBase
	if strings.TrimSpace(e.baseURL) != "" {
		baseURL = e.baseURL
	}

	output, err := e.run(ctx, req, apiKey, baseURL)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return output, nil
}

func (e *businessmapExecutor) run(ctx context.Context, req contract.ExecuteRequest, apiKey, baseURL string) (any, error) {
	switch req.ActionID {
	case "businessmap.list_workspaces":
		query := businessmapQuery(req.Input)
		payload, err := e.request(ctx, apiKey, baseURL, "/workspaces", http.MethodGet, query, nil, false)
		if err != nil {
			return nil, err
		}
		workspaces, err := businessmapListData(payload, "workspaces")
		if err != nil {
			return nil, err
		}

		return map[string]any{"workspaces": workspaces}, nil

	case "businessmap.list_boards":
		query := businessmapQuery(req.Input)
		payload, err := e.request(ctx, apiKey, baseURL, "/boards", http.MethodGet, query, nil, false)
		if err != nil {
			return nil, err
		}
		boards, err := businessmapListData(payload, "boards")
		if err != nil {
			return nil, err
		}

		return map[string]any{"boards": boards}, nil

	case "businessmap.get_board":
		boardID, err := businessmapPositiveInt(req.Input, "board_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, apiKey, baseURL, "/boards/"+strconv.Itoa(boardID), http.MethodGet, nil, nil, true)
		if err != nil {
			return nil, err
		}
		board, err := businessmapObjectData(payload, "board")
		if err != nil {
			return nil, err
		}

		return map[string]any{"board": board}, nil

	case "businessmap.create_board":
		if _, err := businessmapPositiveInt(req.Input, "workspace_id"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		body := businessmapCompact(req.Input)
		payload, err := e.request(ctx, apiKey, baseURL, "/boards", http.MethodPost, nil, body, false)
		if err != nil {
			return nil, err
		}
		board, err := businessmapObjectData(payload, "board")
		if err != nil {
			return nil, err
		}

		return map[string]any{"board": board}, nil

	case "businessmap.update_board":
		boardID, err := businessmapPositiveInt(req.Input, "board_id")
		if err != nil {
			return nil, err
		}
		body := businessmapOmit(req.Input, "board_id")
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one updatable board field is required")
		}
		payload, err := e.request(ctx, apiKey, baseURL, "/boards/"+strconv.Itoa(boardID), http.MethodPatch, nil, body, true)
		if err != nil {
			return nil, err
		}
		board, err := businessmapObjectData(payload, "board")
		if err != nil {
			return nil, err
		}

		return map[string]any{"board": board}, nil

	case "businessmap.list_cards":
		query := businessmapQuery(req.Input)
		payload, err := e.request(ctx, apiKey, baseURL, "/cards", http.MethodGet, query, nil, false)
		if err != nil {
			return nil, err
		}

		return businessmapCardsData(payload)

	case "businessmap.get_card":
		cardID, err := businessmapPositiveInt(req.Input, "card_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, apiKey, baseURL, "/cards/"+strconv.Itoa(cardID), http.MethodGet, nil, nil, true)
		if err != nil {
			return nil, err
		}
		card, err := businessmapObjectData(payload, "card")
		if err != nil {
			return nil, err
		}

		return map[string]any{"card": card}, nil

	case "businessmap.create_card":
		if _, err := businessmapPositiveInt(req.Input, "column_id"); err != nil {
			return nil, err
		}
		if _, err := businessmapPositiveInt(req.Input, "lane_id"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "title"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, apiKey, baseURL, "/cards", http.MethodPost, nil, businessmapCompact(req.Input), false)
		if err != nil {
			return nil, err
		}
		card, err := businessmapObjectData(payload, "card")
		if err != nil {
			return nil, err
		}

		return map[string]any{"card": card}, nil

	case "businessmap.update_card":
		cardID, err := businessmapPositiveInt(req.Input, "card_id")
		if err != nil {
			return nil, err
		}
		body := businessmapOmit(req.Input, "card_id")
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one updatable card field is required")
		}
		payload, err := e.request(ctx, apiKey, baseURL, "/cards/"+strconv.Itoa(cardID), http.MethodPatch, nil, body, true)
		if err != nil {
			return nil, err
		}
		card, err := businessmapObjectData(payload, "card")
		if err != nil {
			return nil, err
		}

		return map[string]any{"card": card}, nil

	default: // businessmap.delete_card
		cardID, err := businessmapPositiveInt(req.Input, "card_id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if reason, ok := req.Input["exceeding_reason"].(string); ok {
			query.Set("exceeding_reason", reason)
		}
		if _, err := e.request(ctx, apiKey, baseURL, "/cards/"+strconv.Itoa(cardID), http.MethodDelete, query, nil, true); err != nil {
			return nil, err
		}

		return map[string]any{"deleted": true}, nil
	}
}

func (e *businessmapExecutor) request(
	ctx context.Context,
	apiKey, baseURL, path, method string,
	query url.Values,
	body any,
	notFoundAsInvalidInput bool,
) (any, error) {
	requestURL := strings.TrimRight(baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Body:    body,
		Headers: map[string]string{"apikey": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	payload := any(map[string]any{})
	if status != http.StatusNoContent && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Businessmap returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := businessmapErrorMessage(payload)
		if message == "" {
			message = "Businessmap request failed with HTTP " + strconv.Itoa(status)
		}
		message = providers.ProviderRedactKey(message, apiKey)
		if notFoundAsInvalidInput && status == http.StatusNotFound {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func readBusinessmapCredential(credentials string) (string, string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Businessmap Connection has no api_key credential.")
	}
	var credential businessmapCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Businessmap Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Businessmap Connection credential needs an apiKey.")
	}
	apiBaseURL, err := normalizeBusinessmapAccountURL(credential.AccountURL)
	if err != nil {
		return "", "", err
	}

	return apiKey, apiBaseURL, nil
}

func normalizeBusinessmapAccountURL(value string) (string, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "businessmap accountUrl is required")
	}
	withProtocol := raw
	if !strings.Contains(withProtocol, "://") {
		withProtocol = "https://" + withProtocol
	}
	parsed, err := url.Parse(withProtocol)
	if err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "businessmap accountUrl is invalid")
	}
	accountHost := strings.ToLower(parsed.Hostname())
	if accountHost == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "businessmap accountUrl is invalid")
	}
	if !strings.Contains(accountHost, ".") {
		accountHost += ".kanbanize.com"
	}
	if !strings.HasSuffix(accountHost, ".kanbanize.com") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "businessmap accountUrl must be a kanbanize.com account host or subdomain")
	}

	return "https://" + accountHost + "/api/v2", nil
}

func businessmapQuery(input map[string]any) url.Values {
	query := url.Values{}
	for key, value := range input {
		if value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, fmt.Sprint(item))
			}
			query.Set(key, strings.Join(parts, ","))
			continue
		}
		query.Set(key, fmt.Sprint(value))
	}

	return query
}

func businessmapCompact(input map[string]any, omit ...string) map[string]any {
	ignored := make(map[string]struct{}, len(omit))
	for _, key := range omit {
		ignored[key] = struct{}{}
	}
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		if _, skip := ignored[key]; skip {
			continue
		}
		body[key] = value
	}

	return body
}

// businessmapOmit drops only the named keys, keeping explicit nulls so an
// update can clear nullable card fields.
func businessmapOmit(input map[string]any, omit ...string) map[string]any {
	ignored := make(map[string]struct{}, len(omit))
	for _, key := range omit {
		ignored[key] = struct{}{}
	}
	body := make(map[string]any, len(input))
	for key, value := range input {
		if _, skip := ignored[key]; skip {
			continue
		}
		body[key] = value
	}

	return body
}

func businessmapPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer", name)
	}

	return value, nil
}

func businessmapWrappedData(payload any, label string) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Businessmap %s response must be an object", label)
	}
	if data, exists := object["data"]; exists {
		return data, nil
	}

	return object, nil
}

func businessmapListData(payload any, label string) ([]any, error) {
	data, err := businessmapWrappedData(payload, label)
	if err != nil {
		return nil, err
	}
	items, ok := data.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Businessmap %s response must be an array", label)
	}

	return items, nil
}

func businessmapObjectData(payload any, label string) (map[string]any, error) {
	data, err := businessmapWrappedData(payload, label)
	if err != nil {
		return nil, err
	}
	object, ok := data.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Businessmap %s response must be an object", label)
	}

	return object, nil
}

func businessmapCardsData(payload any) (any, error) {
	data, err := businessmapWrappedData(payload, "cards")
	if err != nil {
		return nil, err
	}
	if cards, ok := data.([]any); ok {
		return map[string]any{"cards": cards}, nil
	}
	object, ok := data.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Businessmap cards response must be an object")
	}
	cards, ok := object["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Businessmap cards response data must be an array")
	}
	result := map[string]any{"cards": cards}
	if pagination, ok := object["pagination"].(map[string]any); ok {
		result["pagination"] = pagination
	}

	return result, nil
}

func businessmapErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	if nested, ok := object["error"].(map[string]any); ok {
		if message := businessmapErrorMessage(nested); message != "" {
			return message
		}
	}
	if errors, ok := object["errors"].([]any); ok && len(errors) > 0 {
		if text, ok := errors[0].(string); ok {
			return text
		}

		return businessmapErrorMessage(errors[0])
	}

	return ""
}
