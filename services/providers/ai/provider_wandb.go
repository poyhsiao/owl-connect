package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const wandbDefaultMCPEndpoint = "https://mcp.withwandb.com/mcp"

// wandbToolNames maps each wandb action to its upstream MCP tool name.
var wandbToolNames = map[string]string{
	"wandb.compare_artifact_versions": "compare_artifact_versions_tool",
	"wandb.compare_runs":              "compare_runs_tool",
	"wandb.count_weave_traces":        "count_weave_traces_tool",
	"wandb.create_report":             "create_wandb_report_tool",
	"wandb.diagnose_run":              "diagnose_run_tool",
	"wandb.get_artifact_details":      "get_artifact_details_tool",
	"wandb.get_run_history":           "get_run_history_tool",
	"wandb.infer_trace_schema":        "infer_trace_schema_tool",
	"wandb.list_artifact_versions":    "list_artifact_versions_tool",
	"wandb.list_automations":          "list_wandb_automations_tool",
	"wandb.list_entities":             "list_entities_tool",
	"wandb.list_integrations":         "list_wandb_integrations_tool",
	"wandb.list_projects":             "query_wandb_entity_projects",
	"wandb.list_registries":           "list_registries_tool",
	"wandb.list_registry_collections": "list_registry_collections_tool",
	"wandb.log_analysis":              "log_analysis_to_wandb",
	"wandb.probe_project":             "probe_project_tool",
	"wandb.query_wandb":               "query_wandb_tool",
	"wandb.query_weave_traces":        "query_weave_traces_tool",
	"wandb.resolve_trace_roots":       "resolve_trace_roots_tool",
	"wandb.search_docs":               "search_wandb_docs_tool",
	"wandb.summarize_evaluation":      "summarize_evaluation_tool",
}

var wandbRequiredFields = map[string][]string{
	"wandb.compare_artifact_versions": {"artifact_name_a", "artifact_name_b"},
	"wandb.compare_runs":              {"entity_name", "project_name", "run_id_a", "run_id_b"},
	"wandb.count_weave_traces":        {"entity_name", "project_name"},
	"wandb.create_report":             {"entity_name", "project_name", "title"},
	"wandb.diagnose_run":              {"entity_name", "project_name", "run_id"},
	"wandb.get_artifact_details":      {"artifact_name"},
	"wandb.get_run_history":           {"entity_name", "project_name", "run_id"},
	"wandb.infer_trace_schema":        {"entity_name", "project_name"},
	"wandb.list_artifact_versions":    {"collection_name"},
	"wandb.list_registry_collections": {"registry_name"},
	"wandb.log_analysis":              {"entity_name", "project_name", "analysis_name", "data"},
	"wandb.probe_project":             {"entity_name", "project_name"},
	"wandb.query_wandb":               {"query"},
	"wandb.query_weave_traces":        {"entity_name", "project_name"},
	"wandb.resolve_trace_roots":       {"entity_name", "project_name", "trace_ids"},
	"wandb.summarize_evaluation":      {"entity_name", "project_name"},
}

type wandbExecutor struct {
	client   *http.Client
	endpoint string
}

func NewWandbExecutor() *wandbExecutor {
	return &wandbExecutor{client: http.DefaultClient, endpoint: wandbDefaultMCPEndpoint}
}

func (e *wandbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	toolName, ok := wandbToolNames[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, err := providers.ResolveAPIKey(req.Credentials, "Weights & Biases", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	endpoint, err := wandbEndpoint(req.Credentials)
	if err != nil {
		return nil, err
	}
	if e.endpoint != "" && e.endpoint != wandbDefaultMCPEndpoint {
		endpoint = e.endpoint
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range wandbRequiredFields[req.ActionID] {
		if err := wandbRequireField(input, field); err != nil {
			return nil, err
		}
	}

	secret := strings.TrimPrefix(auth.HeaderValue, "Bearer ")
	return providers.MCPClient{
		Client:   e.client,
		Endpoint: endpoint,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json, text/event-stream",
		},
		Label: "Weights & Biases MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: input})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if result.IsError {
			return nil, providers.ProviderRedactError(providers.MCPToolError("Weights & Biases MCP", toolName, result), secret)
		}
		if record, ok := result.StructuredContent.(map[string]any); ok {
			return record, nil
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}
		return map[string]any{"content": providers.MCPContentText(result)}, nil
	})
}

func wandbEndpoint(credentials string) (string, error) {
	var credential struct {
		MCPEndpoint string `json:"mcpEndpoint"`
		Values      struct {
			MCPEndpoint string `json:"mcpEndpoint"`
		} `json:"values"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Weights & Biases Connection credential must be JSON.")
	}
	raw := strings.TrimSpace(credential.MCPEndpoint)
	if raw == "" {
		raw = strings.TrimSpace(credential.Values.MCPEndpoint)
	}
	if raw == "" {
		return wandbDefaultMCPEndpoint, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "mcpEndpoint must be a valid http or https URL without credentials.")
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func wandbRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}
