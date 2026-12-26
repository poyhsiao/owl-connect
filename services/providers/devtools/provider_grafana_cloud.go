package devtools

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

const grafana_cloudAPIBaseURL = "https://grafana.com/api"

type grafana_cloudExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGrafanaCloudExecutor() *grafana_cloudExecutor {
	return &grafana_cloudExecutor{client: http.DefaultClient, baseURL: grafana_cloudAPIBaseURL}
}

var grafana_cloudActionSpecs = map[string]providers.ActionSpec{
	"grafana_cloud.get_billed_usage":       {Method: http.MethodGet, Path: "/orgs/{orgSlug}/billed-usage", Query: []providers.ActionField{{Name: "month", Input: "month", Kind: providers.ActionInt}, {Name: "year", Input: "year", Kind: providers.ActionInt}}},
	"grafana_cloud.get_stack_connectivity": {Method: http.MethodGet, Path: "/instances/{stackSlug}/connections"},
	"grafana_cloud.list_regions":           {Method: http.MethodGet, Path: "/stack-regions"},
	"grafana_cloud.list_stacks":            {Method: http.MethodGet, Path: "/orgs/{orgSlug}/instances", Query: []providers.ActionField{{Name: "pageSize", Input: "pageSize", Kind: providers.ActionInt}, {Name: "pageCursor", Input: "pageCursor"}}},
}

func (e *grafana_cloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := grafana_cloudActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		providers.APIKeyCredential
		OrgSlug string `json:"orgSlug"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Grafana Cloud Connection credential must be JSON with an apiKey.")
	}
	orgSlug := strings.TrimSpace(credential.OrgSlug)
	if orgSlug == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Grafana Cloud Connection credential needs an orgSlug.")
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Grafana Cloud", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := map[string]any{}
	for k, v := range req.Input {
		input[k] = v
	}
	input["orgSlug"] = orgSlug
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, spec, input,
		map[string]string{auth.HeaderName: auth.HeaderValue}, secret)

}
