package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const favroDefaultBaseURL = "https://favro.com/api/v1"

type favroExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFavroExecutor() *favroExecutor {
	return &favroExecutor{client: http.DefaultClient, baseURL: favroDefaultBaseURL}
}

func (e *favroExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey         string `json:"apiKey"`
		Email          string `json:"email"`
		OrganizationID string `json:"organizationId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" ||
		strings.TrimSpace(credential.Email) == "" ||
		strings.TrimSpace(credential.OrganizationID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Favro Connection credential needs apiKey, email and organizationId.")
	}
	secret := credential.APIKey
	derivedAuth := base64.StdEncoding.EncodeToString([]byte(credential.Email + ":" + secret))

	method := http.MethodGet
	path := ""
	query := url.Values{}
	body := map[string]any{}
	wrapKey := ""

	switch req.ActionID {
	case "favro.list_organizations", "favro.list_collections", "favro.list_widgets", "favro.list_cards":
		wrapKey = strings.TrimPrefix(req.ActionID, "favro.list_")
		path = wrapKey
		for key, value := range req.Input {
			if key == "backendIdentifier" {
				continue
			}
			if err := favroAppendParam(query, key, value); err != nil {
				return nil, err
			}
		}
		if req.ActionID == "favro.list_cards" {
			filters := []string{"todoList", "cardCommonId", "cardSequentialId", "widgetCommonId", "columnId", "collectionId"}
			found := false
			for _, key := range filters {
				if _, ok := req.Input[key]; ok {
					found = true
					break
				}
			}
			if !found {
				return nil, contract.Errorf(contract.ErrInvalidInput, "At least one Favro card filter is required.")
			}
		}
	case "favro.get_organization":
		path = "organizations/" + providers.JSEncode(credential.OrganizationID)
		wrapKey = "organization"
	case "favro.get_widget":
		id, err := providers.ProviderInputString(req.Input, "widgetCommonId")
		if err != nil {
			return nil, err
		}
		path = "widgets/" + providers.JSEncode(id)
		wrapKey = "widget"
	case "favro.get_card":
		id, err := providers.ProviderInputString(req.Input, "cardId")
		if err != nil {
			return nil, err
		}
		path = "cards/" + providers.JSEncode(id)
		wrapKey = "card"
		for key, value := range req.Input {
			if key == "cardId" {
				continue
			}
			if err := favroAppendParam(query, key, value); err != nil {
				return nil, err
			}
		}
	case "favro.create_card":
		path = "cards"
		method = http.MethodPost
		wrapKey = "card"
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		for key, value := range req.Input {
			body[key] = value
		}
	case "favro.update_card":
		id, err := providers.ProviderInputString(req.Input, "cardId")
		if err != nil {
			return nil, err
		}
		path = "cards/" + providers.JSEncode(id)
		method = http.MethodPut
		wrapKey = "card"
		for key, value := range req.Input {
			if key != "cardId" {
				body[key] = value
			}
		}
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_card requires a field to update.")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if err := favroValidateEnum(query, "descriptionFormat"); err != nil {
		return nil, err
	}
	if err := favroValidateEnum(body, "descriptionFormat"); err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + "/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization":  "Basic " + derivedAuth,
		"organizationId": credential.OrganizationID,
	}
	if backendID, ok := req.Input["backendIdentifier"].(string); ok && backendID != "" {
		headers["x-favro-backend-identifier"] = backendID
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if method != http.MethodGet && len(body) > 0 {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, favroRedact(err, secret, derivedAuth)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, favroRedact(err, secret, derivedAuth)
	}
	if status < 200 || status >= 300 {
		message := ""
		if record, ok := value.(map[string]any); ok {
			message, _ = record["error"].(string)
		}
		if message == "" {
			message = "Favro request failed with status " + strconv.Itoa(status)
		}
		return nil, favroRedact(providers.ProviderStatusError(status, message), secret, derivedAuth)
	}

	if strings.HasPrefix(req.ActionID, "favro.list_") {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Favro returned a non-object JSON response.")
		}
		page := map[string]any{}
		if entities, exists := record["entities"]; exists {
			page[wrapKey] = entities
		} else if items, exists := record[wrapKey]; exists {
			page[wrapKey] = items
		} else {
			page[wrapKey] = []any{}
		}
		for _, key := range []string{"requestId", "page", "pages", "limit"} {
			if v, exists := record[key]; exists {
				page[key] = v
			}
		}
		page["backendIdentifier"] = nil
		if backendID, ok := record["backendIdentifier"].(string); ok {
			page["backendIdentifier"] = backendID
		}
		return page, nil
	}

	return map[string]any{wrapKey: value}, nil
}

func favroAppendParam(query url.Values, key string, value any) error {
	switch v := value.(type) {
	case nil:
		return nil
	case bool:
		query.Set(key, strconv.FormatBool(v))
	case string:
		query.Set(key, v)
	case float64:
		if v != float64(int64(v)) {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
		}
		query.Set(key, strconv.FormatInt(int64(v), 10))
	case int:
		query.Set(key, strconv.Itoa(v))
	default:
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a scalar.", key)
	}

	return nil
}

func favroValidateEnum(values any, key string) error {
	var raw any
	switch v := values.(type) {
	case url.Values:
		if !v.Has(key) {
			return nil
		}
		raw = v.Get(key)
	case map[string]any:
		raw = v[key]
	}
	if raw == nil {
		return nil
	}
	value, ok := raw.(string)
	if !ok || (value != "plaintext" && value != "markdown") {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be plaintext or markdown.", key)
	}

	return nil
}

func favroRedact(err error, secrets ...string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
	}

	return err
}
