package social

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const linkedinAPIBaseURL = "https://api.linkedin.com"

type LinkedinRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var linkedinRequiredFields = map[string][]string{
	"linkedin.create_article_post": []string{"authorUrn", "commentary", "sourceUrl"},
	"linkedin.create_reshare":      []string{"authorUrn", "parentPostUrn"},
	"linkedin.create_text_post":    []string{"authorUrn", "commentary"},
	"linkedin.delete_post":         []string{"postUrn"},
	"linkedin.get_current_member":  nil,
}

var linkedinRoutes = map[string]LinkedinRoute{
	"linkedin.create_article_post": {
		Method: "POST",
		Path:   "/rest/posts",
	},
	"linkedin.create_reshare": {
		Method: "POST",
		Path:   "/rest/posts",
	},
	"linkedin.create_text_post": {
		Method: "POST",
		Path:   "/rest/posts",
	},
	"linkedin.delete_post": {
		Method: "DELETE",
		Path:   "/rest/posts/{postUrn}",
		PathMap: map[string]string{
			"{postUrn}": "postUrn",
		},
	},
	"linkedin.get_current_member": {
		Method: "GET",
		Path:   "/v2/userinfo",
	},
}

type LinkedinExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLinkedinExecutor() *LinkedinExecutor {
	return &LinkedinExecutor{client: http.DefaultClient, baseURL: linkedinAPIBaseURL}
}

func (e *LinkedinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := linkedinRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "LinkedIn")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range linkedinRequiredFields[req.ActionID] {
		if err := linkedinRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := linkedinRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := linkedinPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := linkedinPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret, "linkedin-version": "202605", "x-restli-protocol-version": "2.0.0"}
	if req.ActionID == "linkedin.delete_post" {
		headers["x-restli-method"] = "DELETE"
	}

	body, err := linkedinCustomBody(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(linkedinStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "LinkedIn"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "LinkedIn"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func linkedinBuildBody(input map[string]any, route LinkedinRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func linkedinRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func linkedinPathValue(input map[string]any, name string) (string, error) {
	if err := linkedinRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func linkedinStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func linkedinCustomBody(action string, input map[string]any) (any, error) {
	switch action {
	case "linkedin.create_text_post":
		return linkedinPostBody(input, nil), nil
	case "linkedin.create_article_post":
		sourceURL := strings.TrimSpace(providers.ProviderStringValue(input["sourceUrl"]))
		if sourceURL == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sourceUrl is required.")
		}
		article := providers.ProviderCompactMap(map[string]any{
			"source":      sourceURL,
			"title":       input["title"],
			"description": input["description"],
			"thumbnail":   input["thumbnailUrn"],
		})
		return linkedinPostBody(input, map[string]any{"article": article}), nil
	case "linkedin.create_reshare":
		parent := strings.TrimSpace(providers.ProviderStringValue(input["parentPostUrn"]))
		if parent == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "parentPostUrn is required.")
		}
		body := linkedinPostBody(input, nil)
		body["reshareContext"] = map[string]any{"parent": parent}
		return body, nil
	default:
		return nil, nil
	}
}

func linkedinPostBody(input map[string]any, content map[string]any) map[string]any {
	author := strings.TrimSpace(providers.ProviderStringValue(input["authorUrn"]))
	if author == "" {
		author = "urn:li:person:me"
	}
	commentary := strings.TrimSpace(providers.ProviderStringValue(input["commentary"]))
	visibility := strings.TrimSpace(providers.ProviderStringValue(input["visibility"]))
	if visibility == "" {
		visibility = "PUBLIC"
	}
	body := map[string]any{
		"author":     author,
		"commentary": commentary,
		"visibility": visibility,
		"distribution": map[string]any{
			"com.linkedin.ugc.ShareContent": map[string]any{"shareCommentary": map[string]any{"text": commentary}},
		},
		"lifecycleState":            "PUBLISHED",
		"isReshareDisabledByAuthor": input["disableReshare"] == true,
	}
	if content != nil {
		body["content"] = content
	}
	return body
}
