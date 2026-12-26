package ai

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
)

const glyphicAPIBaseURL = "https://api.glyphic.ai"

type glyphicExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGlyphicExecutor() *glyphicExecutor {
	return &glyphicExecutor{client: http.DefaultClient, baseURL: glyphicAPIBaseURL}
}

var glyphicActionSpecs = map[string]providers.ActionSpec{
	"glyphic.get_call":               {Method: http.MethodGet, Path: "/v1/calls/{callId}"},
	"glyphic.get_call_media":         {Method: http.MethodGet, Path: "/v1/calls/{callId}/media"},
	"glyphic.get_call_snippets":      {Method: http.MethodGet, Path: "/v1/calls/{callId}/snippets"},
	"glyphic.get_playbook":           {Method: http.MethodGet, Path: "/v1/playbooks/{playbookId}"},
	"glyphic.get_playbook_version":   {Method: http.MethodGet, Path: "/v1/playbooks/{playbookId}/versions/{versionId}"},
	"glyphic.list_call_tags":         {Method: http.MethodGet, Path: "/v1/call_tags/"},
	"glyphic.list_calls":             {Method: http.MethodGet, Path: "/v1/calls/", Query: []providers.ActionField{{Name: "participant_email", Input: "participantEmail"}, {Name: "start_time_from", Input: "startTimeFrom"}, {Name: "start_time_to", Input: "startTimeTo"}, {Name: "title_filter", Input: "titleFilter"}, {Name: "tag_ids", Input: "tagIds", Kind: providers.ActionCSV}, {Name: "cursor", Input: "cursor"}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}, {Name: "direction", Input: "direction", Enum: []string{"next", "prev"}}}},
	"glyphic.list_playbook_versions": {Method: http.MethodGet, Path: "/v1/playbooks/{playbookId}/versions"},
	"glyphic.list_playbooks":         {Method: http.MethodGet, Path: "/v1/playbooks/", Query: []providers.ActionField{{Name: "cursor", Input: "cursor"}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}, {Name: "direction", Input: "direction", Enum: []string{"next", "prev"}}}},
}

func (e *glyphicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := glyphicActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Glyphic", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, spec, req.Input,
		map[string]string{auth.HeaderName: auth.HeaderValue}, secret)

}
