package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const hamsaBaseURL = "https://api.tryhamsa.com"

// HamsaExecutor implements the Hamsa project, voice-agent and TTS-voice reads.
type HamsaExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewHamsaExecutor() *HamsaExecutor {
	return &HamsaExecutor{}
}

func (e *HamsaExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return hamsaBaseURL
}

func (e *HamsaExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *HamsaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "hamsa.get_project", "hamsa.list_voice_agents", "hamsa.get_voice_agent", "hamsa.list_tts_voices":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Hamsa", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "hamsa.get_project":
		payload, err := e.request(ctx, auth, "/v1/projects/by-api-key", nil)
		if err != nil {
			return nil, err
		}
		project, err := hamsaData(payload, "Hamsa project response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"project": project}, nil
	case "hamsa.list_voice_agents":
		query := url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("skip", strconv.Itoa(page))
		}
		if pageSize, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("take", strconv.Itoa(pageSize))
		}
		if search := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "search")); search != "" {
			query.Set("search", search)
		}
		if req.Input["sortOrder"] != nil {
			query.Set("sortField", "createdAt")
			order := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "sortOrder"))
			if order == "" {
				order = "desc"
			}
			query.Set("sortOrder", order)
		}
		hamsaArrayQuery(query, "type", req.Input["types"])
		hamsaArrayQuery(query, "language", req.Input["languages"])

		payload, err := e.request(ctx, auth, "/v2/voice-agents", query)
		if err != nil {
			return nil, err
		}
		data, err := hamsaData(payload, "Hamsa voice agent list response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"total": data["total"], "filtered": data["filtered"], "voiceAgents": data["voiceAgents"]}, nil
	case "hamsa.get_voice_agent":
		voiceAgentID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "voiceAgentId"))
		payload, err := e.request(ctx, auth, "/v2/voice-agents/"+url.PathEscape(voiceAgentID), nil)
		if err != nil {
			return nil, err
		}
		voiceAgent, err := hamsaData(payload, "Hamsa voice agent response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"voiceAgent": voiceAgent}, nil
	default:
		query := url.Values{}
		query.Set("projectId", strings.TrimSpace(providers.ProviderOptionalString(req.Input, "projectId")))
		query.Set("source", strings.TrimSpace(providers.ProviderOptionalString(req.Input, "source")))
		page := 1
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			page = value
		}
		query.Set("page", strconv.Itoa(page))
		perPage := 10
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			perPage = value
		}
		query.Set("perPage", strconv.Itoa(perPage))
		if search := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "search")); search != "" {
			query.Set("q", search)
		}
		for _, name := range []string{"recentlyUsed", "all", "myVoices", "favourite"} {
			if value, ok := req.Input[name].(bool); ok {
				query.Set(name, strconv.FormatBool(value))
			}
		}
		hamsaArrayQuery(query, "gender", req.Input["genders"])
		hamsaArrayQuery(query, "language", req.Input["languages"])
		hamsaArrayQuery(query, "style", req.Input["styles"])
		hamsaArrayQuery(query, "dialectId", req.Input["dialectIds"])

		payload, err := e.request(ctx, auth, "/v2/tts/voices", query)
		if err != nil {
			return nil, err
		}
		data, err := hamsaData(payload, "Hamsa TTS voice list response")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"voices":     data["voices"],
			"totalPages": data["totalPages"],
			"page":       data["page"],
			"totalCount": data["totalCount"],
		}, nil
	}
}

func (e *HamsaExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	var payload any
	if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status >= 200 && status < 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Hamsa returned invalid JSON")
			}
			payload = nil
		}
	}
	if status < 200 || status >= 300 {
		message := ""
		if record, ok := payload.(map[string]any); ok {
			message = strings.TrimSpace(providers.ProviderOptionalString(record, "message"))
		}
		if message == "" {
			message = fmt.Sprintf("Hamsa request failed with status %d", status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func hamsaArrayQuery(query url.Values, name string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		query.Add(name, fmt.Sprint(item))
	}
}

func hamsaData(payload any, label string) (map[string]any, error) {
	record, _ := payload.(map[string]any)
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s did not include data", label)
	}

	return data, nil
}
