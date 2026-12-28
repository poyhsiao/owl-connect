package marketing

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const viralLoopsAPIBaseURL = "https://app.viral-loops.com/api/v3"

type viralLoopsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewViralLoopsExecutor() *viralLoopsExecutor {
	return &viralLoopsExecutor{client: http.DefaultClient, baseURL: viralLoopsAPIBaseURL}
}

var viralLoopsRoutes = map[string]providers.RESTRoute{
	"viral_loops.get_campaign":       {Path: "/campaign/data"},
	"viral_loops.get_campaign_stats": {Path: "/campaign/stats"},
	"viral_loops.get_participant": {
		Path:  "/campaign/participant/data",
		Query: []string{"email", "referralCode"},
	},
	"viral_loops.get_participant_order": {
		Path:  "/campaign/participant/order",
		Query: []string{"email", "referralCode"},
	},
	"viral_loops.get_participant_rank": {
		Path:  "/campaign/participant/rank",
		Query: []string{"email", "referralCode"},
	},
	"viral_loops.get_referrer": {
		Path:  "/campaign/participant/referrer",
		Query: []string{"email", "referralCode"},
	},
	"viral_loops.list_referrals": {
		Path:  "/campaign/participant/referrals",
		Query: []string{"email", "referralCode", "limit", "offset", "conversionStatus"},
	},
	"viral_loops.query_participants": {
		Method: http.MethodPost,
		Path:   "/campaign/participant/query",
		Body:   []string{"referrers", "participants", "filter"},
	},
}

func (e *viralLoopsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Viral Loops",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("apiToken", ""),
		Routes:  viralLoopsRoutes,
		Message: func(payload any, _ int) string {
			return providers.ProviderRESTPayloadMessage(payload)
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			if action == "viral_loops.get_referrer" {
				return map[string]any{"result": payload}, nil
			}
			if _, ok := payload.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Viral Loops returned an invalid payload.")
			}
			return payload, nil
		},
	}, req)
}
