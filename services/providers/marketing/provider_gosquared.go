package marketing

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

const gosquaredAPIBaseURL = "https://api.gosquared.com"

type gosquaredExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoSquaredExecutor() *gosquaredExecutor {
	return &gosquaredExecutor{client: http.DefaultClient, baseURL: gosquaredAPIBaseURL}
}

var gosquaredActionSpecs = map[string]providers.ActionSpec{
	"gosquared.get_now_overview":     {Method: http.MethodGet, Path: "/now/v3/overview", Query: []providers.ActionField{{Name: "from", Input: "from"}, {Name: "to", Input: "to"}, {Name: "dateFormat", Input: "dateFormat"}}},
	"gosquared.get_now_time_series":  {Method: http.MethodGet, Path: "/now/v3/timeSeries", Query: []providers.ActionField{{Name: "from", Input: "from"}, {Name: "to", Input: "to"}, {Name: "interval", Input: "interval"}, {Name: "dateFormat", Input: "dateFormat"}}},
	"gosquared.get_token_info":       {Method: http.MethodGet, Path: "/auth/v1/tokeninfo"},
	"gosquared.get_trends_aggregate": {Method: http.MethodGet, Path: "/trends/v2/aggregate", Query: []providers.ActionField{{Name: "from", Input: "from"}, {Name: "to", Input: "to"}, {Name: "dateFormat", Input: "dateFormat"}, {Name: "format", Kind: providers.ActionConst, Const: "json"}, {Name: "limit", Input: "limit"}, {Name: "interval", Input: "interval", Enum: []string{"hour", "day", "month"}}}},
}

func (e *gosquaredExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := gosquaredActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "GoSquared", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	var credential struct {
		SiteToken string `json:"siteToken"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The GoSquared Connection credential must be JSON with an apiKey.")
	}
	siteToken := providers.ProviderOptionalString(req.Input, "siteToken")
	if siteToken == "" {
		siteToken = strings.TrimSpace(credential.SiteToken)
	}
	specCopy := spec
	specCopy.Query = append([]providers.ActionField{{Name: auth.QueryName, Kind: providers.ActionConst, Const: auth.QueryValue}}, spec.Query...)
	if req.ActionID != "gosquared.get_token_info" {
		if siteToken == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The GoSquared Connection credential needs a siteToken.")
		}
		specCopy.Query = append(specCopy.Query, providers.ActionField{Name: "site_token", Kind: providers.ActionConst, Const: siteToken})
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, specCopy, req.Input, nil, secret)

}
