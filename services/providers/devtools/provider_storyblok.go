package devtools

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

var storyblokBaseURLs = map[string]string{
	"eu": "https://api.storyblok.com/v2/cdn",
	"us": "https://api-us.storyblok.com/v2/cdn",
	"ca": "https://api-ca.storyblok.com/v2/cdn",
	"ap": "https://api-ap.storyblok.com/v2/cdn",
	"cn": "https://app.storyblokchina.cn/v2/cdn",
}

type storyblokCredential struct {
	APIKey   string         `json:"apiKey"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
}

type storyblokExecutor struct {
	client          *http.Client
	baseURLByRegion map[string]string
}

func NewStoryblokExecutor() *storyblokExecutor {
	return &storyblokExecutor{client: http.DefaultClient, baseURLByRegion: storyblokBaseURLs}
}

func (e *storyblokExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential storyblokCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Storyblok Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Storyblok Connection credential needs an apiKey.")
	}
	region := providers.ProviderOptionalString(credential.Values, "region")
	if region == "" {
		region = providers.ProviderOptionalString(credential.Metadata, "region")
	}
	if _, ok := e.baseURLByRegion[strings.ToLower(strings.TrimSpace(region))]; !ok {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Storyblok region must be one of eu, us, ca, ap, or cn.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := ""
	withPagination := false
	switch req.ActionID {
	case "storyblok.get_space":
		path = "/spaces/me"
	case "storyblok.list_stories":
		path, withPagination = "/stories", true
	case "storyblok.get_story":
		story, err := providers.ProviderInputString(input, "story")
		if err != nil {
			return nil, err
		}
		parts := strings.Split(story, "/")
		for i, part := range parts {
			parts[i] = providers.JSEncode(part)
		}
		path = "/stories/" + strings.Join(parts, "/")
	case "storyblok.list_links":
		path, withPagination = "/links", true
	case "storyblok.list_datasources":
		path, withPagination = "/datasources", true
	case "storyblok.list_datasource_entries":
		path, withPagination = "/datasource_entries/", true
	case "storyblok.list_tags":
		path = "/tags"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query := url.Values{}
	query.Set("token", secret)
	for key, value := range input {
		if key == "story" || key == "filter_query" || key == "region" {
			continue
		}
		switch value.(type) {
		case string, bool, float64, int, int64:
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	if filters, ok := input["filter_query"].(map[string]any); ok {
		for field, rawOps := range filters {
			ops, ok := rawOps.(map[string]any)
			if !ok {
				continue
			}
			for operator, value := range ops {
				switch value.(type) {
				case string, bool, float64, int, int64:
					query.Set("filter_query["+field+"]["+operator+"]", providers.ProviderQueryString(value))
				}
			}
		}
	}
	var responseHeaders http.Header
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            e.baseURLByRegion[strings.ToLower(strings.TrimSpace(region))] + path + "?" + query.Encode(),
		Headers:        map[string]string{"accept": "application/json"},
		ResponseHeader: &responseHeaders,
	}, "Storyblok", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Storyblok response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if withPagination && responseHeaders != nil {
		pagination := map[string]any{}
		if total, err := strconv.Atoi(strings.TrimSpace(responseHeaders.Get("total"))); err == nil {
			pagination["total"] = total
		}
		if perPage, err := strconv.Atoi(strings.TrimSpace(responseHeaders.Get("per_page"))); err == nil {
			pagination["per_page"] = perPage
		}
		if len(pagination) > 0 {
			payload["pagination"] = pagination
		}
	}
	return payload, nil
}
