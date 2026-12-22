package services

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
)

// dealroomBaseURL is the Dealroom premium API root.
const dealroomBaseURL = "https://api.dealroom.co/api/v1/"

// DealroomExecutor implements the Dealroom company, investor and transaction searches.
type DealroomExecutor struct {
	Client  *http.Client
	BaseURL string
}

func newDealroomExecutor() *DealroomExecutor {
	return &DealroomExecutor{Client: http.DefaultClient, BaseURL: dealroomBaseURL}
}

func (e *DealroomExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return dealroomBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/") + "/"
}

func (e *DealroomExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

var dealroomFamilies = map[string]string{
	"dealroom.search_companies":    "companies",
	"dealroom.search_investors":    "investors",
	"dealroom.search_transactions": "transactions",
}

func (e *DealroomExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	family, ok := dealroomFamilies[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "Dealroom", apiKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	body, err := dealroomSearchBody(family, req.Input)
	if err != nil {
		return nil, err
	}

	raw, status, err := doProviderCall(ctx, e.client(), providerCall{
		Method: http.MethodPost,
		URL:    e.baseURL() + family,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providerStatusError(status, dealroomErrorMessage(raw))
	}

	return providerJSONObject(raw, "Dealroom")
}

func dealroomSearchBody(family string, input map[string]any) (map[string]any, error) {
	keywordType := providerOptionalString(input, "keywordType")
	keywordMatchType := providerOptionalString(input, "keywordMatchType")
	if _, ok := input["keyword"].([]any); ok && keywordType != "default_next" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "dealroom keyword arrays require keywordType default_next.")
	}
	if (keywordMatchType == "all" || keywordMatchType == "any") && keywordType != "default_next" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "dealroom keywordMatchType %s requires keywordType default_next.", keywordMatchType)
	}

	limit, hasLimit, err := providerOptionalInt(input, "limit")
	if err != nil {
		return nil, err
	}
	offset, hasOffset, err := providerOptionalInt(input, "offset")
	if err != nil {
		return nil, err
	}
	if family == "transactions" {
		effectiveLimit, effectiveOffset := 10, 0
		if hasLimit {
			effectiveLimit = limit
		}
		if hasOffset {
			effectiveOffset = offset
		}
		if effectiveLimit+effectiveOffset > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "dealroom transactions limit plus offset cannot exceed 100.")
		}
	}

	body := map[string]any{}
	for _, field := range []struct {
		input string
		body  string
	}{
		{"keyword", "keyword"},
		{"keywordType", "keyword_type"},
		{"keywordMatchType", "keyword_match_type"},
		{"fields", "fields"},
		{"sort", "sort"},
	} {
		if value, ok := input[field.input]; ok && value != nil {
			body[field.body] = value
		}
	}
	if hasLimit {
		body["limit"] = limit
	}
	if hasOffset {
		body["offset"] = offset
	}
	if formData, ok := input["formData"].(map[string]any); ok {
		form := map[string]any{}
		for _, field := range []struct {
			input string
			body  string
		}{
			{"must", "must"},
			{"should", "should"},
			{"mustNot", "must_not"},
		} {
			if value, ok := formData[field.input]; ok && value != nil {
				form[field.body] = value
			}
		}
		if len(form) > 0 {
			body["form_data"] = form
		}
	}

	return body, nil
}

func dealroomErrorMessage(raw []byte) string {
	payload, err := providerJSONValue(raw)
	if err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "detail"} {
		if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}
