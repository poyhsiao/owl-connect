package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const granolaMCPEndpoint = "https://mcp.granola.ai/mcp"

type GranolaExecutor struct {
	client   *http.Client
	endpoint string
}

func NewGranolaExecutor() *GranolaExecutor {
	return &GranolaExecutor{client: http.DefaultClient, endpoint: granolaMCPEndpoint}
}

var granolaActions = map[string]providers.OAuth2MCPAction{
	"granola.list_meetings": {
		Tool:     "list_meetings",
		ArgConst: map[string]any{"time_range": "last_30_days"},
		ArgMap:   map[string]string{"folder_id": "folder_id"},
	},
	"granola.list_notes": {
		Tool:     "list_meetings",
		ArgConst: map[string]any{"time_range": "last_30_days"},
		ArgMap:   map[string]string{"folder_id": "folder_id"},
	},
	"granola.list_folders": {
		Tool: "list_meeting_folders",
	},
	"granola.get_meetings": {
		Tool:     "get_meetings",
		ArgMap:   map[string]string{"meeting_ids": "meeting_ids"},
		Required: []string{"meeting_ids"},
	},
	"granola.get_meeting_transcript": {
		Tool:     "get_meeting_transcript",
		ArgMap:   map[string]string{"meeting_id": "meeting_id"},
		Required: []string{"meeting_id"},
	},
	"granola.get_note": {
		Tool:     "get_meetings",
		Required: []string{"note_id"},
		Arguments: func(input map[string]any) (map[string]any, error) {
			return map[string]any{"meeting_ids": []any{input["note_id"]}}, nil
		},
	},
}

func (e *GranolaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.OAuth2MCPExecuteAction(ctx, e.client, providers.OAuth2MCPConfig{
		Label:    "Granola",
		Endpoint: e.endpoint,
	}, req.Credentials, req.ActionID, granolaActions, req.Input)
}
