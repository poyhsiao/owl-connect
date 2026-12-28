package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vestaboardAPIBaseURL = "https://cloud.vestaboard.com"

type vestaboardExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVestaboardExecutor() *vestaboardExecutor {
	return &vestaboardExecutor{client: http.DefaultClient, baseURL: vestaboardAPIBaseURL}
}

func (e *vestaboardExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Vestaboard", providers.APIKeyHeader("x-vestaboard-token", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	var path string
	var body map[string]any
	switch strings.TrimPrefix(req.ActionID, "vestaboard.") {
	case "get_current_message":
		path = "/"
	case "send_message":
		method, path = http.MethodPost, "/"
		if text, exists := input["text"]; exists {
			body = providers.ProviderCompactMap(map[string]any{"text": text, "forced": input["forced"]})
		} else {
			body = providers.ProviderCompactMap(map[string]any{"characters": input["characters"], "forced": input["forced"]})
			if body["characters"] == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "text or characters is required.")
			}
		}
	case "get_transition":
		path = "/transition"
	case "set_transition":
		transition := providers.ProviderOptionalString(input, "transition")
		speed := providers.ProviderOptionalString(input, "transitionSpeed")
		if !vestaboardValidTransition(transition) || !vestaboardValidSpeed(speed) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "transition must be classic, wave, drift, or curtain and transitionSpeed must be gentle or fast.")
		}
		method, path = http.MethodPut, "/transition"
		body = map[string]any{"transition": transition, "transitionSpeed": speed}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Vestaboard", providers.JSONAPIRequest{
		Method:  method,
		BaseURL: e.baseURL,
		Path:    path,
		Body:    body,
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard returned a non-object JSON response.")
	}
	switch strings.TrimPrefix(req.ActionID, "vestaboard.") {
	case "get_current_message":
		current, ok := record["currentMessage"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard current message response did not include currentMessage.")
		}
		layout := providers.ProviderStringOrEmpty(current["layout"])
		id := providers.ProviderStringOrEmpty(current["id"])
		if layout == "" || id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard current message response did not include id and layout.")
		}
		characters, err := vestaboardParseLayout(layout)
		if err != nil {
			return nil, err
		}
		columns := 0
		if len(characters) > 0 {
			columns = len(characters[0])
		}
		return map[string]any{"currentMessage": map[string]any{
			"id": id, "layout": layout, "characters": characters, "rows": len(characters), "columns": columns,
		}}, nil
	case "send_message":
		status := providers.ProviderStringOrEmpty(record["status"])
		id := providers.ProviderStringOrEmpty(record["id"])
		created, ok := providers.ProviderInteger(record["created"])
		if status == "" || id == "" || !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard message response did not include status, id, and created.")
		}
		return map[string]any{"status": status, "id": id, "created": created}, nil
	default:
		transition := providers.ProviderStringOrEmpty(record["transition"])
		speed := providers.ProviderStringOrEmpty(record["transitionSpeed"])
		if !vestaboardValidTransition(transition) || !vestaboardValidSpeed(speed) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard transition response did not include valid transition settings.")
		}
		return map[string]any{"transition": transition, "transitionSpeed": speed}, nil
	}
}

func vestaboardValidTransition(value string) bool {
	return value == "classic" || value == "wave" || value == "drift" || value == "curtain"
}

func vestaboardValidSpeed(value string) bool {
	return value == "gentle" || value == "fast"
}

func vestaboardParseLayout(layout string) ([][]int, error) {
	var parsed any
	if err := json.Unmarshal([]byte(layout), &parsed); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard layout was not valid JSON.")
	}
	rows, ok := parsed.([]any)
	if !ok || len(rows) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard layout was not a non-empty grid.")
	}
	out := make([][]int, 0, len(rows))
	width := -1
	for i, row := range rows {
		cells, ok := row.([]any)
		if !ok || len(cells) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard layout row %d was not a non-empty array.", i)
		}
		if width < 0 {
			width = len(cells)
		} else if len(cells) != width {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard layout rows had mixed widths.")
		}
		values := make([]int, 0, len(cells))
		for _, cell := range cells {
			number, ok := providers.ProviderInteger(cell)
			if !ok || number < 0 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Vestaboard layout cell in row %d was not a valid character code.", i)
			}
			values = append(values, number)
		}
		out = append(out, values)
	}
	return out, nil
}
