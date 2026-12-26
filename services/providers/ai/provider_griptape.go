package ai

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
)

const griptapeAPIBaseURL = "https://cloud.griptape.ai/api"

type griptapeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGriptapeExecutor() *griptapeExecutor {
	return &griptapeExecutor{client: http.DefaultClient, baseURL: griptapeAPIBaseURL}
}

var griptapeActionSpecs = map[string]providers.ActionSpec{
	"griptape.cancel_assistant_run":  {Method: http.MethodPost, Path: "/assistant-runs/{assistant_run_id}/cancel"},
	"griptape.create_assistant":      {Method: http.MethodPost, Path: "/assistants", Body: []providers.ActionField{{Name: "name", Input: "name", Required: true}, {Name: "description", Input: "description", Kind: providers.ActionRaw}, {Name: "input", Input: "input", Kind: providers.ActionRaw}, {Name: "model", Input: "model", Kind: providers.ActionRaw}, {Name: "knowledge_base_ids", Input: "knowledge_base_ids", Kind: providers.ActionRaw}, {Name: "retriever_ids", Input: "retriever_ids", Kind: providers.ActionRaw}, {Name: "ruleset_ids", Input: "ruleset_ids", Kind: providers.ActionRaw}, {Name: "structure_ids", Input: "structure_ids", Kind: providers.ActionRaw}, {Name: "tool_ids", Input: "tool_ids", Kind: providers.ActionRaw}}},
	"griptape.create_assistant_run":  {Method: http.MethodPost, Path: "/assistants/{assistant_id}/runs", Body: []providers.ActionField{{Name: "input", Input: "input", Kind: providers.ActionRaw}, {Name: "args", Input: "args", Kind: providers.ActionRaw}, {Name: "model", Input: "model", Kind: providers.ActionRaw}, {Name: "new_thread", Input: "new_thread", Kind: providers.ActionRaw}, {Name: "thread_id", Input: "thread_id", Kind: providers.ActionRaw}, {Name: "knowledge_base_ids", Input: "knowledge_base_ids", Kind: providers.ActionRaw}, {Name: "additional_knowledge_base_ids", Input: "additional_knowledge_base_ids", Kind: providers.ActionRaw}, {Name: "retriever_ids", Input: "retriever_ids", Kind: providers.ActionRaw}, {Name: "additional_retriever_ids", Input: "additional_retriever_ids", Kind: providers.ActionRaw}, {Name: "ruleset_ids", Input: "ruleset_ids", Kind: providers.ActionRaw}, {Name: "additional_ruleset_ids", Input: "additional_ruleset_ids", Kind: providers.ActionRaw}, {Name: "structure_ids", Input: "structure_ids", Kind: providers.ActionRaw}, {Name: "additional_structure_ids", Input: "additional_structure_ids", Kind: providers.ActionRaw}, {Name: "tool_ids", Input: "tool_ids", Kind: providers.ActionRaw}, {Name: "additional_tool_ids", Input: "additional_tool_ids", Kind: providers.ActionRaw}}},
	"griptape.delete_assistant":      {Method: http.MethodDelete, Path: "/assistants/{assistant_id}"},
	"griptape.get_assistant":         {Method: http.MethodGet, Path: "/assistants/{assistant_id}"},
	"griptape.get_assistant_run":     {Method: http.MethodGet, Path: "/assistant-runs/{assistant_run_id}"},
	"griptape.get_organization":      {Method: http.MethodGet, Path: "/organizations/{organization_id}"},
	"griptape.list_assistant_events": {Method: http.MethodGet, Path: "/assistant-runs/{assistant_run_id}/events", Query: []providers.ActionField{{Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}, {Name: "offset", Input: "offset", Kind: providers.ActionInt}}},
	"griptape.list_assistant_runs":   {Method: http.MethodGet, Path: "/assistants/{assistant_id}/runs", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "page_size", Input: "page_size", Kind: providers.ActionPositiveInt}, {Name: "status", Input: "status"}}},
	"griptape.list_assistants":       {Method: http.MethodGet, Path: "/assistants", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "page_size", Input: "page_size", Kind: providers.ActionPositiveInt}}},
	"griptape.list_organizations":    {Method: http.MethodGet, Path: "/organizations"},
	"griptape.update_assistant":      {Method: http.MethodPatch, Path: "/assistants/{assistant_id}", Body: []providers.ActionField{{Name: "name", Input: "name", Kind: providers.ActionRaw}, {Name: "description", Input: "description", Kind: providers.ActionRaw}, {Name: "input", Input: "input", Kind: providers.ActionRaw}, {Name: "model", Input: "model", Kind: providers.ActionRaw}, {Name: "knowledge_base_ids", Input: "knowledge_base_ids", Kind: providers.ActionRaw}, {Name: "retriever_ids", Input: "retriever_ids", Kind: providers.ActionRaw}, {Name: "ruleset_ids", Input: "ruleset_ids", Kind: providers.ActionRaw}, {Name: "structure_ids", Input: "structure_ids", Kind: providers.ActionRaw}, {Name: "tool_ids", Input: "tool_ids", Kind: providers.ActionRaw}}},
}

func (e *griptapeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := griptapeActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Griptape", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, spec, req.Input,
		map[string]string{auth.HeaderName: auth.HeaderValue}, secret)

}
