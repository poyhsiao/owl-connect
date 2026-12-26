package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const postalyticsAPIBaseURL = "https://api.postalytics.com/api/v1"

type postalyticsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPostalyticsExecutor() *postalyticsExecutor {
	return &postalyticsExecutor{client: http.DefaultClient, baseURL: postalyticsAPIBaseURL}
}

func (e *postalyticsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Postalytics", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "postalytics.list_campaigns":
		path = "/campaigns"
	case "postalytics.get_campaign":
		id, err := postalyticsPositiveInt(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		path = "/campaigns/" + strconv.Itoa(id) + "/details"
	case "postalytics.get_campaign_stats":
		id, err := postalyticsPositiveInt(req.Input, "dropId")
		if err != nil {
			return nil, err
		}
		path = "/campaigns/" + strconv.Itoa(id)
	case "postalytics.list_contact_lists":
		path = "/contacts"
	case "postalytics.list_contacts":
		id, err := postalyticsPositiveInt(req.Input, "contactListId")
		if err != nil {
			return nil, err
		}
		path = "/contacts/" + strconv.Itoa(id)
		for _, key := range []string{"limit", "start"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
	case "postalytics.get_contact":
		id, err := postalyticsPositiveInt(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path = "/contacts/details/" + strconv.Itoa(id)
	case "postalytics.list_templates":
		path = "/templates"
	case "postalytics.get_template":
		id, err := postalyticsPositiveInt(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		path = "/templates/" + strconv.Itoa(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{
			"Authorization": auth.HeaderValue, "accept": "application/json", "user-agent": providers.ProviderUserAgent,
		},
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Postalytics", secret, false)
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if req.ActionID == "postalytics.get_campaign" || req.ActionID == "postalytics.get_contact" {
		if _, ok := value.(map[string]any); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Postalytics returned an invalid payload")
		}
	} else {
		if _, ok := value.([]any); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Postalytics returned an invalid payload")
		}
	}
	return value, nil
}

func postalyticsPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return value, nil
}
