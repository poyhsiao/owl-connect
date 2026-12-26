package marketing

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const hubspotMCPEndpoint = "https://mcp.hubspot.com/"

type HubspotExecutor struct {
	client   *http.Client
	endpoint string
}

func NewHubspotExecutor() *HubspotExecutor {
	return &HubspotExecutor{client: http.DefaultClient, endpoint: hubspotMCPEndpoint}
}

func hubspotRelay(input map[string]any) (map[string]any, error) {
	arguments := make(map[string]any, len(input))
	for key, value := range input {
		arguments[key] = value
	}

	return arguments, nil
}

func hubspotRecordAction(tool, objectType string) providers.OAuth2MCPAction {
	return providers.OAuth2MCPAction{
		Tool:     tool,
		Required: []string{"recordId"},
		Arguments: func(input map[string]any) (map[string]any, error) {
			arguments, err := hubspotRelay(input)
			if err != nil {
				return nil, err
			}
			arguments["objectType"] = objectType
			arguments["objectIds"] = []any{input["recordId"]}
			return arguments, nil
		},
	}
}

func hubspotObjectAction(tool, objectType, operation string, required []string) providers.OAuth2MCPAction {
	return providers.OAuth2MCPAction{
		Tool:     tool,
		Required: required,
		Arguments: func(input map[string]any) (map[string]any, error) {
			arguments, err := hubspotRelay(input)
			if err != nil {
				return nil, err
			}
			arguments["objectType"] = objectType
			arguments["operation"] = operation
			if _, ok := arguments["properties"]; !ok && operation == "update" {
				arguments["properties"] = map[string]any{}
			}
			return arguments, nil
		},
	}
}

var hubspotActions = map[string]providers.OAuth2MCPAction{
	"hubspot.search_contacts":               hubspotObjectAction("search_crm_objects", "contacts", "search", nil),
	"hubspot.search_companies":              hubspotObjectAction("search_crm_objects", "companies", "search", nil),
	"hubspot.search_deals":                  hubspotObjectAction("search_crm_objects", "deals", "search", nil),
	"hubspot.search_crm_objects":            {Tool: "search_crm_objects", Arguments: hubspotRelay, Required: []string{"objectType"}},
	"hubspot.get_contact":                   hubspotRecordAction("get_crm_objects", "contacts"),
	"hubspot.get_company":                   hubspotRecordAction("get_crm_objects", "companies"),
	"hubspot.get_deal":                      hubspotRecordAction("get_crm_objects", "deals"),
	"hubspot.get_crm_objects":               {Tool: "get_crm_objects", Arguments: hubspotRelay, Required: []string{"objectType", "objectIds"}},
	"hubspot.create_contact":                hubspotObjectAction("manage_crm_objects", "contacts", "create", []string{"properties"}),
	"hubspot.create_company":                hubspotObjectAction("manage_crm_objects", "companies", "create", []string{"properties"}),
	"hubspot.create_deal":                   hubspotObjectAction("manage_crm_objects", "deals", "create", []string{"properties"}),
	"hubspot.update_contact":                hubspotObjectAction("manage_crm_objects", "contacts", "update", []string{"recordId", "properties"}),
	"hubspot.update_company":                hubspotObjectAction("manage_crm_objects", "companies", "update", []string{"recordId", "properties"}),
	"hubspot.update_deal":                   hubspotObjectAction("manage_crm_objects", "deals", "update", []string{"recordId", "properties"}),
	"hubspot.manage_crm_objects":            {Tool: "manage_crm_objects", Arguments: hubspotRelay},
	"hubspot.list_properties":               {Tool: "get_properties", Arguments: hubspotRelay, Required: []string{"objectType"}},
	"hubspot.get_properties":                {Tool: "get_properties", Arguments: hubspotRelay, Required: []string{"objectType"}},
	"hubspot.get_property":                  {Tool: "get_properties", Arguments: hubspotRelay},
	"hubspot.search_properties":             {Tool: "search_properties", Arguments: hubspotRelay, Required: []string{"objectType", "keywords"}},
	"hubspot.search_owners":                 {Tool: "search_owners", Arguments: hubspotRelay},
	"hubspot.get_user_details":              {Tool: "get_user_details"},
	"hubspot.get_campaign_analytics":        {Tool: "get_campaign_analytics", Arguments: hubspotRelay, Required: []string{"campaignIds"}},
	"hubspot.get_campaign_asset_metrics":    {Tool: "get_campaign_asset_metrics", Arguments: hubspotRelay, Required: []string{"campaignId", "assetType"}},
	"hubspot.get_campaign_asset_types":      {Tool: "get_campaign_asset_types"},
	"hubspot.get_campaign_contacts_by_type": {Tool: "get_campaign_contacts_by_type", Arguments: hubspotRelay, Required: []string{"campaignId", "attributionType"}},
	"hubspot.submit_feedback":               {Tool: "submit_feedback", Arguments: hubspotRelay, Required: []string{"feedback"}},
}

func (e *HubspotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.OAuth2MCPExecuteAction(ctx, e.client, providers.OAuth2MCPConfig{
		Label:    "HubSpot",
		Endpoint: e.endpoint,
	}, req.Credentials, req.ActionID, hubspotActions, req.Input)
}
