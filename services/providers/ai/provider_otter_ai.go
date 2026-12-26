package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const otterAIAPIBaseURL = "https://api.otter.ai"

type otterAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOtterAIExecutor() *otterAIExecutor {
	return &otterAIExecutor{client: http.DefaultClient, baseURL: otterAIAPIBaseURL}
}

func (e *otterAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Otter.ai", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "otter_ai.get_workspace":
		path = "/v1/workspace"
	case "otter_ai.list_channels":
		path = "/v1/channels"
	case "otter_ai.list_channel_members":
		id, err := providers.ProviderInputString(req.Input, "channelId")
		if err != nil {
			return nil, err
		}
		path = "/v1/channels/" + providers.JSEncode(id) + "/members"
	case "otter_ai.list_conversations":
		path = "/v1/conversations"
		if shared, ok, err := providers.OptionalBool(req.Input, "includeShared"); err != nil {
			return nil, err
		} else if ok {
			query.Set("include_shared", strconv.FormatBool(shared))
		}
		if channel := providers.ProviderOptionalString(req.Input, "channelId"); channel != "" {
			query.Set("channel_id", channel)
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if cursor := providers.ProviderOptionalString(req.Input, "cursor"); cursor != "" {
			query.Set("cursor", cursor)
		}
	case "otter_ai.get_conversation":
		id, err := providers.ProviderInputString(req.Input, "conversationId")
		if err != nil {
			return nil, err
		}
		include, ok := req.Input["include"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "include must be an array.")
		}
		items := make([]string, 0, len(include))
		for _, item := range include {
			items = append(items, providers.ProviderStringValue(item))
		}
		path = "/v1/conversations/" + providers.JSEncode(id)
		query.Set("include", strings.Join(items, ","))
	case "otter_ai.get_conversation_audio":
		id, err := providers.ProviderInputString(req.Input, "conversationId")
		if err != nil {
			return nil, err
		}
		path = "/v1/conversations/" + providers.JSEncode(id) + "/audio"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderError("Otter.ai", secret, status, payload), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Otter.ai response.")
	}
	meta, ok := record["meta"].(map[string]any)
	if !ok {
		if _, exists := record["data"]; !exists {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Otter.ai response.")
		}
		meta = map[string]any{}
	}

	switch req.ActionID {
	case "otter_ai.get_workspace":
		return map[string]any{"workspace": record["data"], "meta": meta}, nil
	case "otter_ai.list_channels", "otter_ai.list_channel_members":
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Otter.ai data array.")
		}
		field := "channels"
		if req.ActionID == "otter_ai.list_channel_members" {
			field = "members"
		}
		return map[string]any{field: items, "meta": meta}, nil
	case "otter_ai.list_conversations":
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Otter.ai conversations data.")
		}
		nextCursor, _ := meta["next_cursor"].(string)
		return map[string]any{
			"conversations": items, "hasMore": meta["has_more"] == true, "nextCursor": nextCursor, "meta": meta,
		}, nil
	case "otter_ai.get_conversation":
		conversation, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Otter.ai conversation data.")
		}
		relationships, ok := conversation["relationships"].(map[string]any)
		if !ok {
			relationships, _ = record["relationships"].(map[string]any)
		}
		if relationships == nil {
			relationships = map[string]any{}
		}
		return map[string]any{"conversation": conversation, "relationships": relationships, "meta": meta}, nil
	case "otter_ai.get_conversation_audio":
		audio, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Otter.ai conversation audio data.")
		}
		audioURL, _ := audio["url"].(string)
		if audioURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Otter.ai conversation audio URL is missing.")
		}
		return map[string]any{"audioUrl": audioURL, "audio": audio, "meta": meta, "raw": payload}, nil
	}

	return payload, nil
}
