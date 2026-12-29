package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lifxAPIBaseURL = "https://api.lifx.com/v1"

type lifxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLifxExecutor() *lifxExecutor {
	return &lifxExecutor{client: http.DefaultClient, baseURL: lifxAPIBaseURL}
}

func (e *lifxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "lifx.list_lights", "lifx.set_state", "lifx.toggle_power", "lifx.turn_effects_off",
		"lifx.list_scenes", "lifx.activate_scene", "lifx.validate_color":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "LIFX", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	var body map[string]any
	query := url.Values{}
	selector := providers.ProviderOptionalString(req.Input, "selector")
	if selector == "" {
		selector = "all"
	}

	switch req.ActionID {
	case "lifx.list_lights":
		path = "/lights/" + providers.JSEncode(selector)
	case "lifx.set_state":
		path = "/lights/" + providers.JSEncode(selector) + "/state"
		method = http.MethodPut
		body = lifxCompact(req.Input, "power", "color", "brightness", "duration", "infrared", "fast")
	case "lifx.toggle_power":
		path = "/lights/" + providers.JSEncode(selector) + "/toggle"
		method = http.MethodPost
		body = lifxCompact(req.Input, "duration")
	case "lifx.turn_effects_off":
		path = "/lights/" + providers.JSEncode(selector) + "/effects/off"
		method = http.MethodPost
		body = lifxCompact(map[string]any{"power_off": req.Input["powerOff"]}, "power_off")
	case "lifx.list_scenes":
		path = "/scenes"
	case "lifx.activate_scene":
		sceneUUID, err := providers.ProviderInputString(req.Input, "sceneUuid")
		if err != nil {
			return nil, err
		}
		path = "/scenes/scene_id:" + providers.JSEncode(sceneUUID) + "/activate"
		method = http.MethodPut
		body = lifxCompact(req.Input, "duration", "ignore", "overrides", "fast")
	case "lifx.validate_color":
		color, err := providers.ProviderInputString(req.Input, "color")
		if err != nil {
			return nil, err
		}
		path = "/color"
		query.Set("string", color)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LIFX response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(lifxErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	switch req.ActionID {
	case "lifx.list_lights":
		items, _ := payload.([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{"lights": items}, nil
	case "lifx.list_scenes":
		items, _ := payload.([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{"scenes": items}, nil
	case "lifx.validate_color":
		return payload, nil
	default:
		if payload == nil || payload == "" {
			return map[string]any{"accepted": true, "results": []any{}}, nil
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LIFX response must be an object.")
		}
		results, _ := record["results"].([]any)
		if results == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LIFX response is missing results.")
		}
		return map[string]any{"accepted": false, "results": results}, nil
	}
}

func lifxCompact(input map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			out[key] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func lifxErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"error", "message", "detail"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	if text, ok := payload.(string); ok {
		return text
	}
	return ""
}
