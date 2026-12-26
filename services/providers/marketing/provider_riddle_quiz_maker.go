package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const riddleBaseURL = "https://www.riddle.com/creator/api/v3/"

type riddleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRiddleQuizMakerExecutor() *riddleExecutor {
	return &riddleExecutor{client: http.DefaultClient, baseURL: riddleBaseURL}
}

func (e *riddleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Riddle Quiz Maker", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, query := http.MethodGet, "", url.Values{}
	var body any
	switch req.ActionID {
	case "riddle_quiz_maker.list_riddles":
		method, path, body = http.MethodPost, "riddle/list", providers.ProviderCompactMap(input)
	case "riddle_quiz_maker.get_riddle":
		id, err := providers.ProviderInputString(input, "riddleUuid")
		if err != nil {
			return nil, err
		}
		path = "riddle/" + providers.JSEncode(id)
	case "riddle_quiz_maker.rename_riddle":
		id, err := providers.ProviderInputString(input, "riddleUuid")
		if err != nil {
			return nil, err
		}
		title, err := providers.ProviderInputString(input, "title")
		if err != nil {
			return nil, err
		}
		path, body = "riddle/rename/"+providers.JSEncode(id), map[string]any{"title": title}
	case "riddle_quiz_maker.publish_riddle", "riddle_quiz_maker.unpublish_riddle":
		id, err := providers.ProviderInputString(input, "riddleUuid")
		if err != nil {
			return nil, err
		}
		action := strings.TrimPrefix(strings.TrimSuffix(req.ActionID, "_riddle"), "riddle_quiz_maker.")
		method, path = http.MethodPost, "riddle/"+action+"/"+providers.JSEncode(id)
	case "riddle_quiz_maker.get_embed_code":
		id, err := providers.ProviderInputString(input, "riddleUuid")
		if err != nil {
			return nil, err
		}
		path = "riddle/embed-code/" + providers.JSEncode(id)
	case "riddle_quiz_maker.list_projects":
		path = "project/list"
		if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("pageSize", strconv.Itoa(value))
		}
	case "riddle_quiz_maker.get_project":
		id, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "project/" + providers.JSEncode(id)
	case "riddle_quiz_maker.list_tags":
		method, path = http.MethodPost, "tag/list"
		if value, ok := input["project"]; ok && value != nil {
			body = map[string]any{"project": value}
		}
	case "riddle_quiz_maker.list_riddle_tags":
		id, err := providers.ProviderInputString(input, "riddleUuid")
		if err != nil {
			return nil, err
		}
		path = "tag/riddle/list/" + providers.JSEncode(id)
	case "riddle_quiz_maker.add_riddle_tag":
		id, err := providers.ProviderInputString(input, "riddleUuid")
		if err != nil {
			return nil, err
		}
		if input["id"] != nil && input["name"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "provide either id or name, not both.")
		}
		payload := map[string]any{}
		for _, key := range []string{"id", "name"} {
			if value, ok := input[key]; ok && value != nil {
				payload[key] = value
			}
		}
		path, body = "tag/riddle/"+providers.JSEncode(id), payload
	case "riddle_quiz_maker.remove_riddle_tag":
		id, err := providers.ProviderInputString(input, "riddleUuid")
		if err != nil {
			return nil, err
		}
		tagID, err := providers.ProviderInputString(input, "tagId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "tag/riddle/"+providers.JSEncode(id)+"/"+providers.JSEncode(tagID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Riddle")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	success, hasSuccess := payload["success"].(bool)
	if status < 200 || status >= 300 || hasSuccess && !success {
		return nil, providers.ProviderRedactError(riddleStatusError(status, payload), secret)
	}
	data := payload["data"]
	switch req.ActionID {
	case "riddle_quiz_maker.get_embed_code":
		code, ok := data.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Riddle embed-code response did not include a string data value.")
		}
		return map[string]any{"embedCode": code}, nil
	case "riddle_quiz_maker.list_riddles", "riddle_quiz_maker.list_projects":
		out := map[string]any{"pagination": payload["pagination"]}
		if out["pagination"] == nil {
			out["pagination"] = nil
		}
		if req.ActionID == "riddle_quiz_maker.list_projects" {
			items, ok := data.([]any)
			if !ok {
				object, _ := data.(map[string]any)
				if object != nil {
					if list, ok := object["items"].([]any); ok {
						items = list
					} else if list, ok := object["projects"].([]any); ok {
						items = list
					}
				}
			}
			if items == nil {
				items = []any{}
			}
			out["projects"] = items
			return out, nil
		}
		items, ok := data.([]any)
		if !ok {
			items = []any{}
		}
		out["riddles"] = items
		return out, nil
	case "riddle_quiz_maker.list_tags", "riddle_quiz_maker.list_riddle_tags":
		items, ok := data.([]any)
		if !ok {
			items = []any{}
		}
		return map[string]any{"tags": items}, nil
	case "riddle_quiz_maker.remove_riddle_tag":
		object, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Riddle remove-tag response data must be an object.")
		}
		return map[string]any{"riddle": object}, nil
	case "riddle_quiz_maker.get_project":
		object, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Riddle project response data must be an object.")
		}
		return map[string]any{"project": object}, nil
	default:
		object, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Riddle response data must be an object.")
		}
		return map[string]any{"riddle": object}, nil
	}
}

func riddleStatusError(status int, payload any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "Riddle request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
