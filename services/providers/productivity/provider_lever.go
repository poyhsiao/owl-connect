package productivity

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const leverAPIBaseURL = "https://api.lever.co/v1"

type leverExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLeverExecutor() *leverExecutor {
	return &leverExecutor{client: http.DefaultClient, baseURL: leverAPIBaseURL}
}

func (e *leverExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "lever.list_postings", "lever.get_posting", "lever.list_opportunities",
		"lever.get_opportunity", "lever.list_opportunity_notes", "lever.create_opportunity_note":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	key, err := providers.ParseAPIKeyCredential(req.Credentials, "Lever")
	if err != nil {
		return nil, err
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(key+":"))
	redact := func(err error) error {
		return providers.ProviderRedactError(err, key)
	}

	var path string
	query := url.Values{}
	var body map[string]any
	method := http.MethodGet
	resultKey := ""

	switch req.ActionID {
	case "lever.list_postings":
		path = "/postings"
		leverQuery(query, req.Input, map[string]string{
			"offset": "offset", "limit": "limit", "state": "state", "team": "team",
			"location": "location", "department": "department", "owner": "owner", "tag": "tag",
		})
		resultKey = "postings"
	case "lever.get_posting":
		id, err := providers.ProviderInputString(req.Input, "postingId")
		if err != nil {
			return nil, err
		}
		path = "/postings/" + providers.JSEncode(id)
		resultKey = "posting"
	case "lever.list_opportunities":
		path = "/opportunities"
		leverQuery(query, req.Input, map[string]string{
			"offset": "offset", "limit": "limit", "createdAtStart": "createdAtStart", "createdAtEnd": "createdAtEnd",
			"updatedAtStart": "updatedAtStart", "updatedAtEnd": "updatedAtEnd", "stageId": "stage_id",
			"postingId": "posting_id", "archiveReasonId": "archive_reason_id", "contact": "contact", "expand": "expand",
		})
		resultKey = "opportunities"
	case "lever.get_opportunity":
		id, err := providers.ProviderInputString(req.Input, "opportunityId")
		if err != nil {
			return nil, err
		}
		path = "/opportunities/" + providers.JSEncode(id)
		resultKey = "opportunity"
	case "lever.list_opportunity_notes":
		id, err := providers.ProviderInputString(req.Input, "opportunityId")
		if err != nil {
			return nil, err
		}
		path = "/opportunities/" + providers.JSEncode(id) + "/notes"
		leverQuery(query, req.Input, map[string]string{"offset": "offset", "limit": "limit"})
		resultKey = "notes"
	case "lever.create_opportunity_note":
		id, err := providers.ProviderInputString(req.Input, "opportunityId")
		if err != nil {
			return nil, err
		}
		value, err := providers.ProviderInputString(req.Input, "value")
		if err != nil {
			return nil, err
		}
		path = "/opportunities/" + providers.JSEncode(id) + "/notes"
		method = http.MethodPost
		body = map[string]any{"value": value}
		resultKey = "note"
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target,
		Headers: map[string]string{"authorization": authorization}, Body: body,
	})
	if err != nil {
		return nil, redact(err)
	}
	payload, parseErr := providers.ProviderJSONObject(raw, "Lever response")
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = map[string]any{"message": strings.TrimSpace(string(raw))}
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lever response must be a JSON object.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(leverErrorMessage(payload, status), key)
		return nil, redact(providers.ProviderStatusError(status, message))
	}
	result := map[string]any{resultKey: payload["data"]}
	if method == http.MethodGet && resultKey != "posting" && resultKey != "opportunity" {
		result["page"] = map[string]any{
			"hasNext": payload["hasNext"] == true,
			"next":    providers.ProviderNullableString(payload["next"]),
		}
	}
	return result, nil
}

func leverQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		if value, ok := input[inputKey]; ok && value != nil {
			text := providers.ProviderStringValue(value)
			if text != "" {
				query.Set(queryKey, text)
			}
		}
	}
}

func leverErrorMessage(payload map[string]any, status int) string {
	for _, key := range []string{"message", "error", "detail"} {
		if value := providers.ProviderOptionalString(payload, key); value != "" {
			return value
		}
	}
	return ""
}
