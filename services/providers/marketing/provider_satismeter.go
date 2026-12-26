package marketing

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

const satismeterBaseURL = "https://app.satismeter.com/api/v3"

type satismeterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSatismeterExecutor() *satismeterExecutor {
	return &satismeterExecutor{client: http.DefaultClient, baseURL: satismeterBaseURL}
}

func (e *satismeterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SatisMeter", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "satismeter.get_project", "satismeter.list_surveys":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID)
		if req.ActionID == "satismeter.list_surveys" {
			path += "/campaigns"
		}
	case "satismeter.get_survey":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		campaignID, err := providers.ProviderInputString(input, "campaignId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID) + "/campaigns/" + providers.JSEncode(campaignID)
	case "satismeter.list_project_responses", "satismeter.list_survey_responses", "satismeter.get_survey_statistics":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID)
		if req.ActionID == "satismeter.list_project_responses" {
			path += "/responses"
		} else {
			campaignID, err := providers.ProviderInputString(input, "campaignId")
			if err != nil {
				return nil, err
			}
			path += "/campaigns/" + providers.JSEncode(campaignID)
			if req.ActionID == "satismeter.list_survey_responses" {
				path += "/responses"
			} else {
				path += "/statistics"
			}
		}
		for _, key := range []string{"startDate", "endDate", "pageCursor"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		if req.ActionID != "satismeter.get_survey_statistics" {
			if size, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
				return nil, err
			} else if ok {
				query.Set("pageSize", strconv.Itoa(size))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(satismeterUpstreamError(raw, status, secret), secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "SatisMeter")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	data := payload["data"]
	switch req.ActionID {
	case "satismeter.get_project", "satismeter.get_survey":
		object, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SatisMeter response field data must be an object.")
		}
		if req.ActionID == "satismeter.get_project" {
			return map[string]any{"project": object}, nil
		}
		return map[string]any{"survey": object}, nil
	case "satismeter.list_surveys":
		items, ok := data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SatisMeter response field data must be an array.")
		}
		return map[string]any{"surveys": items}, nil
	case "satismeter.list_project_responses", "satismeter.list_survey_responses":
		items, ok := data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SatisMeter response field data must be an array.")
		}
		page, _ := payload["page"].(map[string]any)
		if page == nil {
			page = map[string]any{}
		}
		return map[string]any{"responses": items, "page": page}, nil
	default:
		object, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SatisMeter response field data must be an object.")
		}
		return map[string]any{"statistics": object}, nil
	}
}

func satismeterUpstreamError(raw []byte, status int, secret string) error {
	message := ""
	var payload map[string]any
	if json.Unmarshal(raw, &payload) == nil {
		if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
			if first, ok := errors[0].(map[string]any); ok {
				message = providers.ProviderStringOrEmpty(first["title"])
			}
		}
	}
	if message == "" {
		message = providers.ProviderExtractErrorMessage(raw)
	}
	if message == "" {
		message = "satismeter request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
