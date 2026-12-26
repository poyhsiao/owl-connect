package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const knackBaseURL = "https://api.knack.com/v1"

type knackCredential struct {
	APIKey   string         `json:"apiKey"`
	AppID    string         `json:"appId"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
}

// knackExecutor implements the Knack object record CRUD actions.
type knackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKnackExecutor() *knackExecutor {
	return &knackExecutor{client: http.DefaultClient, baseURL: knackBaseURL}
}

func (e *knackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := knackParseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "knack.list_records", "knack.create_record":
		objectKey, err := providers.ProviderInputString(req.Input, "objectKey")
		if err != nil {
			return nil, err
		}
		path = "/objects/" + providers.JSEncode(objectKey) + "/records"
		if format := providers.ProviderOptionalString(req.Input, "format"); format != "" {
			if err := knackFormat(format); err != nil {
				return nil, err
			}
			query.Set("format", format)
		}
		if req.ActionID == "knack.list_records" {
			method = http.MethodGet
			if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
				return nil, err
			} else if ok {
				if page < 1 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
				}
				query.Set("page", strconv.Itoa(page))
			}
			if rows, ok, err := providers.ProviderOptionalInt(req.Input, "rowsPerPage"); err != nil {
				return nil, err
			} else if ok {
				if rows < 1 || rows > 1000 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "rowsPerPage must be between 1 and 1000.")
				}
				query.Set("rows_per_page", strconv.Itoa(rows))
			}
			if sortField := providers.ProviderOptionalString(req.Input, "sortField"); sortField != "" {
				query.Set("sort_field", sortField)
			}
			if sortOrder := providers.ProviderOptionalString(req.Input, "sortOrder"); sortOrder != "" {
				if sortOrder != "asc" && sortOrder != "desc" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "sortOrder must be asc or desc.")
				}
				query.Set("sort_order", sortOrder)
			}
			if filters, ok := req.Input["filters"].(map[string]any); ok {
				raw, err := json.Marshal(filters)
				if err != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "filters is not JSON serializable.")
				}
				query.Set("filters", string(raw))
			}
		} else {
			method = http.MethodPost
			record, ok := req.Input["record"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "record must be an object.")
			}
			body = record
		}
	case "knack.get_record", "knack.update_record", "knack.delete_record":
		objectKey, err := providers.ProviderInputString(req.Input, "objectKey")
		if err != nil {
			return nil, err
		}
		recordID, err := providers.ProviderInputString(req.Input, "recordId")
		if err != nil {
			return nil, err
		}
		if recordID == "." || recordID == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "recordId must not be a dot path segment.")
		}
		path = "/objects/" + providers.JSEncode(objectKey) + "/records/" + providers.JSEncode(recordID)
		switch req.ActionID {
		case "knack.get_record":
			method = http.MethodGet
			if format := providers.ProviderOptionalString(req.Input, "format"); format != "" {
				if err := knackFormat(format); err != nil {
					return nil, err
				}
				query.Set("format", format)
			}
		case "knack.update_record":
			method = http.MethodPut
			if format := providers.ProviderOptionalString(req.Input, "format"); format != "" {
				if err := knackFormat(format); err != nil {
					return nil, err
				}
				query.Set("format", format)
			}
			record, ok := req.Input["record"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "record must be an object.")
			}
			body = record
		default:
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{
		"Accept":                 "application/json",
		"X-Knack-Application-Id": credential.AppID,
		"X-Knack-REST-API-Key":   credential.APIKey,
	}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, knackStatusError(raw, status, credential.APIKey)
	}
	if status < 200 || status >= 300 {
		return nil, knackStatusError(raw, status, credential.APIKey)
	}

	switch req.ActionID {
	case "knack.list_records":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Knack list response is not an object.")
		}
		items, ok := object["records"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Knack list response is missing records.")
		}
		records := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Knack record is not an object.")
			}
			records = append(records, record)
		}
		return map[string]any{
			"records":      records,
			"currentPage":  providers.ProviderNullableNumber(object["current_page"]),
			"totalPages":   providers.ProviderNullableNumber(object["total_pages"]),
			"totalRecords": providers.ProviderNullableNumber(object["total_records"]),
			"raw":          object,
		}, nil
	case "knack.delete_record":
		rawRecord, _ := payload.(map[string]any)
		if rawRecord == nil {
			rawRecord = map[string]any{}
		}
		return map[string]any{"deleted": true, "recordId": req.Input["recordId"], "raw": rawRecord}, nil
	default:
		if _, ok := payload.(map[string]any); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Knack record response is not an object.")
		}
		return map[string]any{"record": payload}, nil
	}
}

func knackParseCredential(credentials string) (knackCredential, error) {
	var credential knackCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Knack Connection credential must be JSON with an apiKey.")
	}
	if strings.TrimSpace(credential.APIKey) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Knack Connection credential needs an apiKey.")
	}
	if credential.AppID == "" {
		credential.AppID, _ = credential.Values["appId"].(string)
	}
	if credential.AppID == "" {
		credential.AppID, _ = credential.Metadata["appId"].(string)
	}
	if strings.TrimSpace(credential.AppID) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Knack Connection needs an appId.")
	}

	return credential, nil
}

func knackFormat(format string) error {
	switch format {
	case "html", "raw", "both":
		return nil
	default:
		return contract.Errorf(contract.ErrInvalidInput, "format must be html, raw or both.")
	}
}

func knackStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		switch typed := value.(type) {
		case string:
			message = strings.TrimSpace(typed)
		case map[string]any:
			if text, ok := typed["message"].(string); ok {
				message = text
			} else if text, ok := typed["error"].(string); ok {
				message = text
			} else if errors, ok := typed["errors"].([]any); ok {
				parts := make([]string, 0, len(errors))
				for _, item := range errors {
					switch child := item.(type) {
					case string:
						parts = append(parts, child)
					case map[string]any:
						for _, field := range []string{"message", "reason"} {
							if text, _ := child[field].(string); text != "" {
								parts = append(parts, text)
								break
							}
						}
					}
				}
				message = strings.Join(parts, "; ")
			}
		}
	}
	if message == "" {
		message = "Knack request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
