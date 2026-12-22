package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const signaturelyBaseURL = "https://api.signaturely.com/api/v1"

// SignaturelyExecutor implements the Signaturely folder actions.
type SignaturelyExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewSignaturelyExecutor() *SignaturelyExecutor {
	return &SignaturelyExecutor{}
}

func (e *SignaturelyExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return signaturelyBaseURL
}

func (e *SignaturelyExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *SignaturelyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "signaturely.list_folders", "signaturely.get_folder", "signaturely.create_folder", "signaturely.rename_folder":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Signaturely", providers.APIKeyHeader("Authorization", "Api-Key "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "signaturely.list_folders":
		query := url.Values{}
		for _, name := range []string{"page", "limit"} {
			value, ok, err := providers.ProviderOptionalInt(req.Input, name)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required", name)
			}
			query.Set(name, strconv.Itoa(value))
		}
		for _, name := range []string{"folderId", "orderingKey", "orderingDirection"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, name)); value != "" {
				query.Set(name, value)
			}
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "api-integrations/folders?"+query.Encode(), nil)
		if err != nil {
			return nil, err
		}

		return signaturelyList(payload)
	case "signaturely.get_folder":
		value, ok := req.Input["id"]
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id is required")
		}
		segment := "null"
		if value != nil {
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "id is required")
			}
			segment = strings.TrimSpace(text)
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "api-integrations/folders/"+url.PathEscape(segment), nil)
		if err != nil {
			return nil, err
		}

		return signaturelyFolder(payload)
	case "signaturely.create_folder":
		title, err := providers.ProviderInputString(req.Input, "title")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"title": strings.TrimSpace(title)}
		if value, ok := req.Input["parentId"]; ok {
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "parentId is required")
			}
			body["parentId"] = strings.TrimSpace(text)
		}
		payload, err := e.request(ctx, auth, http.MethodPost, "api-integrations/folders", body)
		if err != nil {
			return nil, err
		}

		return signaturelyFolder(payload)
	default:
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		title, err := providers.ProviderInputString(req.Input, "title")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodPatch, "api-integrations/folders/"+url.PathEscape(strings.TrimSpace(id)), map[string]any{"title": strings.TrimSpace(title)})
		if err != nil {
			return nil, err
		}

		return signaturelyFolder(payload)
	}
}

func (e *SignaturelyExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, body map[string]any) (any, error) {
	endpoint := strings.TrimRight(e.baseURL(), "/") + "/" + path

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	var payload any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Signaturely returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := ""
		if record, ok := payload.(map[string]any); ok {
			for _, field := range []string{"message", "detail"} {
				if text, ok := record[field].(string); ok && text != "" {
					message = text
					break
				}
			}
			if message == "" {
				if nested, ok := record["error"].(map[string]any); ok {
					if text, ok := nested["message"].(string); ok {
						message = text
					}
				}
			}
		}
		if message == "" {
			message = fmt.Sprintf("Signaturely request failed with HTTP %d", status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func signaturelyList(payload any) (map[string]any, error) {
	record, err := signaturelyRecord(payload, "Signaturely response")
	if err != nil {
		return nil, err
	}
	items, ok := record["items"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Signaturely folder items are missing")
	}
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		folder, err := signaturelyRecord(item, "folder item")
		if err != nil {
			return nil, err
		}
		id, err := signaturelyString(folder["id"], "folder id")
		if err != nil {
			return nil, err
		}
		title, err := signaturelyString(folder["title"], "folder title")
		if err != nil {
			return nil, err
		}
		documents, err := signaturelyInteger(folder["documentsCount"], "documentsCount")
		if err != nil {
			return nil, err
		}
		folders, err := signaturelyInteger(folder["foldersCount"], "foldersCount")
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, map[string]any{
			"id": id, "title": title, "documentsCount": documents, "foldersCount": folders,
		})
	}
	result := map[string]any{"items": normalized}
	for _, field := range []string{"itemCount", "totalItems", "itemsPerPage", "totalPages", "currentPage"} {
		value, err := signaturelyInteger(record[field], field)
		if err != nil {
			return nil, err
		}
		result[field] = value
	}

	return result, nil
}

func signaturelyFolder(payload any) (map[string]any, error) {
	record, err := signaturelyRecord(payload, "Signaturely response")
	if err != nil {
		return nil, err
	}
	id, err := signaturelyString(record["id"], "folder id")
	if err != nil {
		return nil, err
	}
	title, err := signaturelyString(record["title"], "folder title")
	if err != nil {
		return nil, err
	}
	var parentID any
	if record["parentId"] == nil {
		parentID = nil
	} else {
		parentID, err = signaturelyString(record["parentId"], "folder parentId")
		if err != nil {
			return nil, err
		}
	}
	documents, err := signaturelyInteger(record["documentsCount"], "documentsCount")
	if err != nil {
		return nil, err
	}
	folders, err := signaturelyInteger(record["foldersCount"], "foldersCount")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id": id, "title": title, "parentId": parentID, "documentsCount": documents, "foldersCount": folders,
	}, nil
}

func signaturelyRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is missing", label)
	}

	return record, nil
}

func signaturelyString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s is missing", field)
	}

	return strings.TrimSpace(text), nil
}

func signaturelyInteger(value any, field string) (int, error) {
	switch number := value.(type) {
	case int:
		return number, nil
	case float64:
		if !math.IsNaN(number) && number == math.Trunc(number) {
			return int(number), nil
		}
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "Signaturely %s is missing", field)
}
