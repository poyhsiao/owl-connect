package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const kickofflabsBaseURL = "https://api.kickofflabs.com/v2"

// kickofflabsExecutor implements the KickoffLabs campaign read actions.
type kickofflabsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKickofflabsExecutor() *kickofflabsExecutor {
	return &kickofflabsExecutor{client: http.DefaultClient, baseURL: kickofflabsBaseURL}
}

func (e *kickofflabsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "KickoffLabs", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	route := ""
	switch req.ActionID {
	case "kickofflabs.list_campaigns":
		route = "/campaigns"
	case "kickofflabs.get_campaign_stats", "kickofflabs.list_campaign_actions":
		campaignID, ok, err := providers.ProviderOptionalInt(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		if !ok || campaignID < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "campaignId must be a positive integer.")
		}
		tail := "actions"
		if req.ActionID == "kickofflabs.get_campaign_stats" {
			tail = "stats"
		}
		route = "/" + strconv.Itoa(campaignID) + "/" + tail
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	target := strings.TrimRight(e.baseURL, "/") + route + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, kickofflabsStatusError(raw, status, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if req.ActionID == "kickofflabs.list_campaigns" || req.ActionID == "kickofflabs.list_campaign_actions" {
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KickoffLabs list response was not an array.")
		}
		if req.ActionID == "kickofflabs.list_campaigns" {
			return map[string]any{"campaigns": items}, nil
		}
		return map[string]any{"actions": items}, nil
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "KickoffLabs campaign stats response was not an object.")
	}

	return payload, nil
}

func kickofflabsStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			for _, field := range []string{"message", "error"} {
				if text, _ := object[field].(string); text != "" {
					message = text
					break
				}
			}
		}
	}
	if message == "" {
		message = "KickoffLabs request failed with HTTP " + strconv.Itoa(status)
	}
	message = providers.ProviderRedactKey(message, secret)

	return providers.ProviderStatusError(status, message)
}
