package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	placidDefaultBaseURL = "https://api.placid.app"
	placidTemplatesPath  = "/api/rest/templates"
	placidImagesPath     = "/api/rest/images"
)

type placidExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlacidExecutor() *placidExecutor {
	return &placidExecutor{client: http.DefaultClient, baseURL: placidDefaultBaseURL}
}

func (e *placidExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Placid", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Placid Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var query url.Values
	var body map[string]any
	accepted := []int{http.StatusOK}
	switch req.ActionID {
	case "placid.list_templates":
		path = placidTemplatesPath
		if pageURL := providers.ProviderOptionalString(input, "page_url"); pageURL != "" {
			parsed, err := url.Parse(pageURL)
			base, _ := url.Parse(e.baseURL)
			if err != nil || parsed.Scheme == "" || parsed.Host == "" ||
				parsed.Scheme != base.Scheme || parsed.Host != base.Host ||
				strings.TrimRight(parsed.Path, "/") != placidTemplatesPath {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page_url must be a Placid templates pagination URL under %s.", placidTemplatesPath)
			}
			path = parsed.Path
			query = parsed.Query()
		}
		for _, field := range []string{"collection_id", "title_filter", "tag", "order_by"} {
			if value := providers.ProviderOptionalString(input, field); value != "" {
				if query == nil {
					query = url.Values{}
				}
				query.Set(field, value)
			}
		}
	case "placid.get_template":
		uuid, err := providers.ProviderInputString(input, "template_uuid")
		if err != nil {
			return nil, err
		}
		path = placidTemplatesPath + "/" + url.PathEscape(uuid)
	case "placid.create_image":
		uuid, err := providers.ProviderInputString(input, "template_uuid")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, placidImagesPath
		body = map[string]any{"template_uuid": uuid}
		if value := providers.ProviderOptionalString(input, "webhook_success"); value != "" {
			body["webhook_success"] = value
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "create_now"); err != nil {
			return nil, err
		} else if ok {
			body["create_now"] = value
		}
		for _, field := range []string{"passthrough", "layers", "modifications", "transfer"} {
			if value, exists := input[field]; exists && value != nil {
				body[field] = value
			}
		}
		if errors, ok := input["errors"].([]any); ok {
			body["errors"] = errors
		}
	case "placid.get_image", "placid.delete_image":
		id, ok, err := providers.ProviderOptionalNumber(input, "image_id")
		if err != nil || !ok || id != float64(int(id)) || id < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "image_id must be a positive integer.")
		}
		path = placidImagesPath + "/" + providers.ProviderStringValue(id)
		if req.ActionID == "placid.delete_image" {
			method = http.MethodDelete
			accepted = []int{http.StatusOK, http.StatusNoContent}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	var rawBody string
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Placid request body is invalid.")
		}
		rawBody = string(encoded)
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: headers,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	okStatus := false
	for _, want := range accepted {
		if status == want {
			okStatus = true
			break
		}
	}
	if !okStatus {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Placid")
	}
	if req.ActionID == "placid.delete_image" {
		return map[string]any{"deleted": true}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Placid returned invalid JSON.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Placid response must be a JSON object.")
	}
	switch req.ActionID {
	case "placid.list_templates":
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Placid template list response is invalid.")
		}
		templates := make([]any, 0, len(items))
		for _, item := range items {
			template, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Placid template must be an object.")
			}
			templates = append(templates, placidNormalizeTemplate(template))
		}
		links := placidObject(record["links"])
		meta := placidObject(record["meta"])
		return map[string]any{
			"templates": templates,
			"links": map[string]any{
				"first": providers.ProviderNullableString(links["first"]),
				"last":  providers.ProviderNullableString(links["last"]),
				"prev":  providers.ProviderNullableString(links["prev"]),
				"next":  providers.ProviderNullableString(links["next"]),
			},
			"meta": map[string]any{"path": providers.ProviderNullableString(meta["path"]), "per_page": providers.ProviderNullableNumber(meta["per_page"]), "raw": meta},
		}, nil
	case "placid.get_template":
		return map[string]any{"template": placidNormalizeTemplate(record)}, nil
	default:
		return map[string]any{"image": placidNormalizeImage(record)}, nil
	}
}

func placidObject(value any) map[string]any {
	if object, ok := value.(map[string]any); ok {
		return object
	}
	return map[string]any{}
}

func placidNormalizeTemplate(record map[string]any) map[string]any {
	layers := make([]any, 0)
	if items, ok := record["layers"].([]any); ok {
		for _, item := range items {
			layer := placidObject(item)
			layers = append(layers, map[string]any{"name": layer["name"], "type": layer["type"]})
		}
	}
	tags := make([]any, 0)
	if items, ok := record["tags"].([]any); ok {
		for _, item := range items {
			tags = append(tags, providers.ProviderStringValue(item))
		}
	}
	return map[string]any{
		"uuid":      providers.ProviderStringValue(record["uuid"]),
		"title":     providers.ProviderStringValue(record["title"]),
		"thumbnail": providers.ProviderNullableString(record["thumbnail"]),
		"tags":      tags,
		"layers":    layers,
		"raw":       record,
	}
}

func placidNormalizeImage(record map[string]any) map[string]any {
	return map[string]any{
		"id":          providers.ProviderStringValue(record["id"]),
		"status":      providers.ProviderStringValue(record["status"]),
		"image_url":   providers.ProviderNullableString(record["image_url"]),
		"polling_url": providers.ProviderNullableString(record["polling_url"]),
		"raw":         record,
	}
}
