package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	contentfulGraphqlGlobalBaseURL = "https://graphql.contentful.com"
	contentfulGraphqlEUBaseURL     = "https://graphql.eu.contentful.com"
)

type contentfulGraphqlExecutor struct {
	client  *http.Client
	baseURL string
}

func NewContentfulGraphqlExecutor() *contentfulGraphqlExecutor {
	return &contentfulGraphqlExecutor{client: http.DefaultClient, baseURL: contentfulGraphqlGlobalBaseURL}
}

func (e *contentfulGraphqlExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "contentful_graphql.execute_query" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Contentful GraphQL", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		SpaceID       string `json:"spaceId"`
		EnvironmentID string `json:"environmentId"`
		Region        string `json:"region"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Contentful GraphQL Connection credential must be JSON with apiKey and spaceId.")
	}

	spaceID := providers.ProviderOptionalString(req.Input, "spaceId")
	if spaceID == "" {
		spaceID = strings.TrimSpace(credential.SpaceID)
	}
	if spaceID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Contentful GraphQL Connection credential needs a spaceId.")
	}
	environmentID := providers.ProviderOptionalString(req.Input, "environmentId")
	if environmentID == "" {
		environmentID = strings.TrimSpace(credential.EnvironmentID)
	}
	if environmentID == "" {
		environmentID = "master"
	}
	region, err := contentfulGraphqlRegion(providers.ProviderOptionalString(req.Input, "region"), "region")
	if err != nil {
		return nil, err
	}
	if region == "" {
		region, err = contentfulGraphqlRegion(credential.Region, "region")
		if err != nil {
			return nil, err
		}
	}
	if region == "" {
		region = "global"
	}
	query, err := providers.ProviderInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"query": query}
	if variables, exists := req.Input["variables"]; exists && variables != nil {
		object, ok := variables.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "variables must be an object.")
		}
		body["variables"] = object
	}
	if operationName := providers.ProviderOptionalString(req.Input, "operationName"); operationName != "" {
		body["operationName"] = operationName
	}

	base := e.baseURL
	if base == contentfulGraphqlGlobalBaseURL && region == "eu" {
		base = contentfulGraphqlEUBaseURL
	}
	target := strings.TrimRight(base, "/") + "/content/v1/spaces/" + providers.JSEncode(spaceID) + "/environments/" + providers.JSEncode(environmentID)
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodPost,
		URL:            target,
		Body:           body,
		Headers:        map[string]string{auth.HeaderName: auth.HeaderValue},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := contentfulGraphqlDecode(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Contentful GraphQL returned an invalid payload.")
	}
	out := map[string]any{}
	if value, exists := record["data"]; exists {
		if value != nil {
			if _, ok := value.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Contentful GraphQL data must be an object or null.")
			}
		}
		out["data"] = value
	}
	if value, exists := record["errors"]; exists {
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Contentful GraphQL errors must be an array.")
		}
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Contentful GraphQL error entries must be objects.")
			}
		}
		out["errors"] = items
	}
	if value, exists := record["extensions"]; exists {
		if _, ok := value.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Contentful GraphQL extensions must be an object.")
		}
		out["extensions"] = value
	}
	if value := header.Get("x-contentful-request-id"); value != "" {
		out["requestId"] = value
	}
	for field, name := range map[string]string{
		"queryCost":            "x-contentful-graphql-query-cost",
		"rateLimitSecondLimit": "x-contentful-ratelimit-second-limit",
		"rateLimitReset":       "x-contentful-ratelimit-reset",
	} {
		if parsed, err := strconv.Atoi(header.Get(name)); err == nil {
			out[field] = parsed
		}
	}
	return out, nil
}

func contentfulGraphqlRegion(value, name string) (string, error) {
	region := strings.ToLower(strings.TrimSpace(value))
	if region == "" {
		return "", nil
	}
	if region == "global" || region == "eu" {
		return region, nil
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "%s must be global or eu.", name)
}

func contentfulGraphqlDecode(raw []byte) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, strings.TrimSpace(string(raw))
	}
	if record, ok := value.(map[string]any); ok {
		if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
			return value, strings.TrimSpace(message)
		}
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if errObj, ok := item.(map[string]any); ok {
					if message, ok := errObj["message"].(string); ok && strings.TrimSpace(message) != "" {
						return value, strings.TrimSpace(message)
					}
				}
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
