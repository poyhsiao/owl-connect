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

const craftmypdfDefaultAPIBaseURL = "https://api.craftmypdf.com/v1"

type craftmypdfExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCraftmypdfExecutor() *craftmypdfExecutor {
	return &craftmypdfExecutor{client: http.DefaultClient, baseURL: craftmypdfDefaultAPIBaseURL}
}

func (e *craftmypdfExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "craftmypdf.get_account_info", "craftmypdf.list_templates", "craftmypdf.get_template", "craftmypdf.create_pdf":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CraftMyPDF", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		APIBaseURL string `json:"apiBaseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The CraftMyPDF Connection credential must be JSON with apiKey.")
	}
	if _, err := craftmypdfResolveBaseURL(credential.APIBaseURL); err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "craftmypdf.get_account_info":
		path = "/get-account-info"
	case "craftmypdf.list_templates":
		path = "/list-templates"
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			query.Set("offset", strconv.Itoa(offset))
		}
		if group := providers.ProviderOptionalString(req.Input, "groupName"); group != "" {
			query.Set("group_name", group)
		}
	case "craftmypdf.get_template":
		path = "/get-template"
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		query.Set("template_id", templateID)
		if version := providers.ProviderOptionalString(req.Input, "version"); version != "" {
			query.Set("version", version)
		}
	case "craftmypdf.create_pdf":
		method = http.MethodPost
		path = "/create"
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		data, exists := req.Input["data"]
		if !exists {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be a non-empty JSON string or object.")
		}
		switch data.(type) {
		case string, map[string]any:
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be a non-empty JSON string or object.")
		}
		body = map[string]any{"template_id": templateID, "data": data, "export_type": "json"}
		for field, key := range map[string]string{
			"load_data_from": "loadDataFrom", "version": "version", "output_file": "outputFile",
			"paging": "paging",
		} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				body[field] = value
			}
		}
		for field, key := range map[string]string{
			"expiration": "expiration", "image_resample_res": "imageResampleResolution",
		} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				body[field] = value
			}
		}
		for field, key := range map[string]string{
			"direct_download": "directDownload", "cloud_storage": "cloudStorage",
		} {
			if value, ok := req.Input[key].(bool); ok {
				if value {
					body[field] = 1
				} else {
					body[field] = 0
				}
			}
		}
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := craftmypdfDecode(raw, status)
	if status < 200 || status >= 300 || message != "" {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CraftMyPDF returned an invalid response body.")
	}
	switch req.ActionID {
	case "craftmypdf.get_account_info":
		return map[string]any{"account": craftmypdfNormalize(record, []string{
			"username", "quota_counter", "quota_max", "template_counter", "template_max", "created_at",
		}, map[string]string{
			"username": "username", "quota_counter": "quotaCounter", "quota_max": "quotaMax",
			"template_counter": "templateCounter", "template_max": "templateMax", "created_at": "createdAt",
		})}, nil
	case "craftmypdf.list_templates":
		items, _ := record["templates"].([]any)
		templates := make([]any, 0, len(items))
		for _, item := range items {
			template, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "CraftMyPDF template must be an object.")
			}
			templates = append(templates, craftmypdfNormalize(template, []string{
				"template_id", "name", "status", "created_at", "updated_at", "group_name",
			}, map[string]string{
				"template_id": "templateId", "name": "name", "status": "status",
				"created_at": "createdAt", "updated_at": "updatedAt", "group_name": "groupName",
			}))
		}
		return map[string]any{"templates": templates}, nil
	case "craftmypdf.get_template":
		name, _ := record["name"].(string)
		bodyText, _ := record["body"].(string)
		if name == "" || bodyText == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CraftMyPDF response missing name or body.")
		}
		return map[string]any{"template": map[string]any{
			"name": name, "body": bodyText, "sampleDataJson": record["json"],
		}}, nil
	default:
		file, _ := record["file"].(string)
		ref, _ := record["transaction_ref"].(string)
		if file == "" || ref == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CraftMyPDF response missing file or transaction_ref.")
		}
		anchors, _ := record["anchors"].([]any)
		if anchors == nil {
			anchors = []any{}
		}
		return map[string]any{"fileUrl": file, "transactionRef": ref, "anchors": anchors}, nil
	}
}

func craftmypdfResolveBaseURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return craftmypdfDefaultAPIBaseURL, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl must be a valid https URL without credentials.")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "api.craftmypdf.com" && !(strings.HasPrefix(host, "api-") && strings.HasSuffix(host, ".craftmypdf.com")) {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl host is invalid.")
	}
	path := strings.TrimRight(parsed.Path, "/")
	if path != "" && path != "/v1" {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl must point to a CraftMyPDF region root or its /v1 API base URL.")
	}
	return "https://" + parsed.Host + "/v1", nil
}

func craftmypdfNormalize(record map[string]any, required []string, rename map[string]string) map[string]any {
	out := map[string]any{}
	for _, key := range required {
		value, exists := record[key]
		if !exists || value == nil {
			return nil
		}
		name := rename[key]
		if name == "" {
			name = key
		}
		out[name] = value
	}
	return out
}

func craftmypdfDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "CraftMyPDF returned invalid JSON."
	}
	if record, ok := value.(map[string]any); ok {
		apiStatus, _ := record["status"].(string)
		if apiStatus == "error" || status < 200 || status >= 300 {
			for _, key := range []string{"message", "error"} {
				if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
					return value, strings.TrimSpace(text)
				}
			}
			return value, "CraftMyPDF request failed."
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
