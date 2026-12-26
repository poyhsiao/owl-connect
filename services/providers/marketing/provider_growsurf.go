package marketing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const growsurfAPIBaseURL = "https://api.growsurf.com/v2"

type growsurfExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGrowsurfExecutor() *growsurfExecutor {
	return &growsurfExecutor{client: http.DefaultClient, baseURL: growsurfAPIBaseURL}
}

func (e *growsurfExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "GrowSurf", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "growsurf.get_team", "growsurf.list_campaigns", "growsurf.get_campaign",
		"growsurf.list_participants", "growsurf.create_participant", "growsurf.update_participant",
		"growsurf.delete_participant", "growsurf.trigger_referral", "growsurf.cancel_delayed_referral":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	method := http.MethodGet
	var path, query, body string
	switch req.ActionID {
	case "growsurf.get_team":
		path = "/team"
	case "growsurf.list_campaigns":
		path = "/campaigns"
	default:
		campaignID, err := growsurfPathSegment(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		path = "/campaign/" + campaignID
		switch req.ActionID {
		case "growsurf.get_campaign":
		case "growsurf.list_participants":
			path += "/participants"
			values := url.Values{}
			if text := growsurfScalar(req.Input["nextId"]); text != "" {
				values.Set("nextId", text)
			}
			if text := growsurfScalar(req.Input["limit"]); text != "" {
				values.Set("limit", text)
			}
			if metadata, ok := req.Input["metadata"].(map[string]any); ok {
				for key, value := range metadata {
					if text := providers.ProviderStringValue(value); text != "" {
						values.Set("metadata["+key+"]", text)
					}
				}
			}
			query = values.Encode()
		case "growsurf.create_participant", "growsurf.update_participant":
			method = http.MethodPost
			if req.ActionID == "growsurf.create_participant" {
				path += "/participant"
			} else {
				participant, err := growsurfPathSegment(req.Input, "participantIdOrEmail")
				if err != nil {
					return nil, err
				}
				path += "/participant/" + participant
			}
			body = "participant"
		case "growsurf.delete_participant", "growsurf.trigger_referral", "growsurf.cancel_delayed_referral":
			participant, err := growsurfPathSegment(req.Input, "participantIdOrEmail")
			if err != nil {
				return nil, err
			}
			path += "/participant/" + participant + "/ref"
			switch req.ActionID {
			case "growsurf.delete_participant":
				method, path = http.MethodDelete, strings.TrimSuffix(path, "/ref")
			case "growsurf.trigger_referral":
				method, body = http.MethodPost, "referral"
			default:
				method = http.MethodDelete
			}
		default:
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
	}

	call := providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
		},
	}
	if query != "" {
		call.URL += "?" + query
	}
	if body == "participant" {
		payload, ok := req.Input["participant"]
		if !ok || payload == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "participant must be an object.")
		}
		call.Body = payload
		call.Headers["content-type"] = "application/json"
	} else if body == "referral" {
		call.Body = map[string]any{"delayInDays": req.Input["delayInDays"]}
		call.Headers["content-type"] = "application/json"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(growsurfErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "GrowSurf response must be an object.")
	}

	return payload, nil
}

func growsurfScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	default:
		return providers.ProviderStringValue(value)
	}
}

func growsurfPathSegment(input map[string]any, field string) (string, error) {
	value, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s cannot be a dot segment.", field)
	}

	return providers.JSEncode(value), nil
}

func growsurfErrorMessage(payload any, status int) string {
	record, _ := payload.(map[string]any)
	parts := make([]string, 0, 2)
	for _, key := range []string{"code", "message", "name"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, ": ")
	}

	return fmt.Sprintf("GrowSurf request failed with status %d", status)
}
