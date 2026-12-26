package knowledge

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const (
	patsnapMCPOrigin         = "https://connect.patsnap.com"
	patsnapCoreEndpoint      = patsnapMCPOrigin + "/1458a4/mcp"
	patsnapLandscapeEndpoint = patsnapMCPOrigin + "/59100a/mcp"
	patsnapDesignEndpoint    = patsnapMCPOrigin + "/937ec6/mcp"
	patsnapCoreServer        = "core_patents"
	patsnapLandscapeServer   = "patent_landscape"
	patsnapDesignServer      = "design_infringement"
)

type patsnapMCPExecutor struct {
	client   *http.Client
	endpoint string
	server   string
}

func NewPatsnapMCPExecutor() *patsnapMCPExecutor {
	return &patsnapMCPExecutor{client: http.DefaultClient}
}

var patsnapMCPEndpoints = map[string]string{
	patsnapCoreServer:      patsnapCoreEndpoint,
	patsnapLandscapeServer: patsnapLandscapeEndpoint,
	patsnapDesignServer:    patsnapDesignEndpoint,
}

func (e *patsnapMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "patsnap_mcp.")
	if action == req.ActionID {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Patsnap MCP", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	server, toolName := patsnapMCPRoute(action)
	if server == "" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	arguments := map[string]any{}
	for key, value := range input {
		if key != "server" && value != nil {
			arguments[key] = value
		}
	}
	if action == "list_tools" {
		if requested := providers.ProviderOptionalString(input, "server"); requested != "" {
			if _, ok := patsnapMCPEndpoints[requested]; !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "server must be one of core_patents, patent_landscape, design_infringement.")
			}
			server = requested
		}
	}
	for _, name := range patsnapMCPRequiredInputs[action] {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	endpoint := e.endpoint
	if endpoint == "" {
		endpoint = patsnapMCPEndpoints[server]
	}
	run := func(session *mcp.ClientSession) (any, error) {
		if action == "list_tools" {
			tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
			if err != nil {
				return nil, err
			}
			items := make([]any, 0, len(tools.Tools))
			for _, tool := range tools.Tools {
				items = append(items, map[string]any{
					"name": tool.Name, "description": tool.Description,
					"inputSchema": tool.InputSchema, "annotations": tool.Annotations,
				})
			}
			return map[string]any{"server": server, "tools": items}, nil
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("Patsnap MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}

		return map[string]any{"result": result}, nil
	}
	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: endpoint,
		Headers:  map[string]string{"Authorization": "Bearer " + secret, "accept": "application/json, text/event-stream"},
		Label:    "Patsnap MCP",
	}.WithSession(ctx, run)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return out, nil
}

func patsnapMCPRoute(action string) (string, string) {
	switch {
	case action == "list_tools":
		return patsnapCoreServer, ""
	case strings.HasPrefix(action, "landscape_"):
		return patsnapLandscapeServer, strings.TrimPrefix(action, "landscape_")
	case strings.HasPrefix(action, "design_"):
		return patsnapDesignServer, strings.TrimPrefix(action, "design_")
	case patsnapMCPCoreActions[action]:
		return patsnapCoreServer, action
	default:
		return "", ""
	}
}

var patsnapMCPRequiredInputs = map[string][]string{
	"abstract_translated":                      {"lang"},
	"claim_translated":                         {"lang"},
	"description_translated":                   {"lang"},
	"design_get_stage_result":                  {"stage", "task_id"},
	"design_get_task_status":                   {"task_id"},
	"design_submit_workflow":                   {"url"},
	"landscape_applicant_rank":                 {"query_text"},
	"landscape_applicant_technology_analysis":  {"query_text"},
	"landscape_applicant_trend":                {"query_text"},
	"landscape_cooperation_applicant_analysis": {"query_text"},
	"landscape_domain_map":                     {"query_text"},
	"landscape_famn_rank":                      {"query_text"},
	"landscape_get_rec_office_year":            {"query_text"},
	"landscape_info":                           {"patent_number"},
	"landscape_list":                           {"query_text"},
	"landscape_map_3d":                         {"query_text"},
	"landscape_rec_office":                     {"query_text"},
	"landscape_refered_rank":                   {"query_text"},
	"landscape_search_patents_facet":           {"field", "query_text"},
	"landscape_search_patents_statistics":      {"field", "query_text"},
	"landscape_search_patents_v3":              {"query_text"},
	"landscape_search_patents_with_detail":     {"lang", "query_text"},
	"landscape_tech_applicant_dist":            {"query_text"},
	"landscape_technology_constitute":          {"query_text"},
	"landscape_technology_life_cycle":          {"query_text"},
	"landscape_trend":                          {"query_text"},
	"search_patents":                           {"query_text"},
}

var patsnapMCPCoreActions = map[string]bool{
	"abstract_image": true, "abstract_translated": true, "award_data": true,
	"bibliography": true, "claim_translated": true, "claims": true,
	"customs_data": true, "description": true, "description_translated": true,
	"family": true, "forward_citation": true, "fulltext_image": true,
	"get_patent_legal_status": true, "legal_data": true, "license_data": true,
	"pdf": true, "pledge_data": true, "reexamination_invalidation": true,
	"search_patents": true, "transfer_data": true,
}
