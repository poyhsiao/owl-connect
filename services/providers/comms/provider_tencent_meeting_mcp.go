package comms

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const tencentMeetingMCPEndpoint = "https://mcp.meeting.tencent.com/mcp/wemeet-open/v1"

var tencentMeetingMCPRequired = map[string][]string{
	"apply_record_permission_commit":  {"meeting_record_id"},
	"apply_record_permission_prepare": {"meeting_record_id"},
	"cancel_meeting":                  {"meeting_id"},
	"get_meeting":                     {"meeting_id"},
	"get_meeting_by_code":             {"meeting_code"},
	"get_meeting_invitees":            {"meeting_id"},
	"get_meeting_participants":        {"meeting_id"},
	"get_record_addresses":            {"meeting_record_id"},
	"get_smart_minutes":               {"record_file_id"},
	"get_transcripts_details":         {"pid", "record_file_id"},
	"get_transcripts_paragraphs":      {"record_file_id"},
	"get_waiting_room":                {"meeting_id"},
	"schedule_meeting":                {"subject"},
	"search_transcripts":              {"record_file_id", "text"},
	"update_meeting":                  {"meeting_id"},
}

type tencentMeetingMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewTencentMeetingMCPExecutor() *tencentMeetingMCPExecutor {
	return &tencentMeetingMCPExecutor{client: http.DefaultClient, endpoint: tencentMeetingMCPEndpoint}
}

func (e *tencentMeetingMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Tencent Meeting MCP", providers.APIKeyHeader("X-Tencent-Meeting-Token", ""))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "tencent_meeting_mcp.")
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var toolName string
	var arguments map[string]any
	switch action {
	case "list_tools":
		out, err := e.withSession(ctx, secret, func(session *mcp.ClientSession) (any, error) {
			result, err := session.ListTools(ctx, nil)
			if err != nil {
				return nil, err
			}
			tools := make([]any, 0, len(result.Tools))
			for _, tool := range result.Tools {
				entry := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
				if tool.Description != "" {
					entry["description"] = tool.Description
				}
				if tool.Annotations != nil {
					entry["annotations"] = tool.Annotations
				}
				tools = append(tools, entry)
			}
			return map[string]any{"tools": tools}, nil
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return out, nil
	case "call_tool":
		toolName, err = providers.ProviderInputString(input, "toolName")
		if err != nil {
			return nil, err
		}
		if value, exists := input["arguments"]; exists && value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be an object.")
			}
			arguments = record
		}
	default:
		required, known := tencentMeetingMCPRequired[action]
		if !known && action != "get_records_list" && action != "get_user_ended_meetings" && action != "get_user_meetings" {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
		for _, key := range required {
			if _, err := providers.ProviderInputString(input, key); err != nil {
				return nil, err
			}
		}
		toolName = action
		arguments = make(map[string]any, len(input)+1)
		for key, value := range input {
			arguments[key] = value
		}
	}
	if arguments == nil {
		arguments = map[string]any{}
	}
	if _, exists := arguments["_client_info"]; !exists {
		arguments["_client_info"] = map[string]any{"os": "unknown", "agent": "Oomol Connect"}
	}

	out, err := e.withSession(ctx, secret, func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("Tencent Meeting MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}
		return map[string]any{"result": result}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func (e *tencentMeetingMCPExecutor) withSession(
	ctx context.Context,
	secret string,
	run func(*mcp.ClientSession) (any, error),
) (any, error) {
	return providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers: map[string]string{
			"X-Tencent-Meeting-Token": secret,
			"X-Skill-Version":         "1.0.12",
		},
		Label:            "Tencent Meeting MCP",
		MaxResponseBytes: 16 << 20,
	}.WithSession(ctx, run)
}
