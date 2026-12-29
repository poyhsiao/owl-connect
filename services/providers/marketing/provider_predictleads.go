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

const predictleadsAPIBaseURL = "https://predictleads.com/api/v3"

type predictleadsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPredictleadsExecutor() *predictleadsExecutor {
	return &predictleadsExecutor{client: http.DefaultClient, baseURL: predictleadsAPIBaseURL}
}

var predictleadsSuffixes = map[string]string{
	"predictleads.lookup_company":             "",
	"predictleads.list_job_openings":          "/job_openings",
	"predictleads.list_news_events":           "/news_events",
	"predictleads.list_technology_detections": "/technology_detections",
	"predictleads.list_financing_events":      "/financing_events",
}

func (e *predictleadsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	suffix, ok := predictleadsSuffixes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "PredictLeads")
	if err != nil {
		return nil, err
	}
	var extra struct {
		APIToken string `json:"apiToken"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &extra); err != nil || strings.TrimSpace(extra.APIToken) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PredictLeads Connection credential needs an apiToken.")
	}
	apiToken := strings.TrimSpace(extra.APIToken)

	domain, err := providers.ProviderInputString(req.Input, "domain")
	if err != nil {
		return nil, err
	}
	target := e.baseURL + "/companies/" + providers.JSEncode(domain) + suffix
	if suffix != "" {
		query := url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
	}
	call := providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{
			"X-Api-Key": apiKey, "X-Api-Token": apiToken,
			"accept": "application/json", "user-agent": providers.ProviderUserAgent,
		},
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "PredictLeads", apiToken, false)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiToken, apiKey)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiToken, apiKey)
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "PredictLeads response must be an object")
	}
	return value, nil
}
