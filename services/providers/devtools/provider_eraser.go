package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const eraserBaseURL = "https://app.eraser.io/api"

type eraserExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEraserExecutor() *eraserExecutor {
	return &eraserExecutor{client: http.DefaultClient, baseURL: eraserBaseURL}
}

var eraserActions = map[string]bool{
	"eraser.generate_diagram_from_prompt": true,
	"eraser.generate_diagram_from_dsl":    true,
	"eraser.list_files":                   true,
	"eraser.create_file":                  true,
	"eraser.get_file":                     true,
	"eraser.update_file":                  true,
	"eraser.archive_file":                 true,
	"eraser.list_diagrams":                true,
	"eraser.create_diagram":               true,
	"eraser.get_diagram":                  true,
	"eraser.update_diagram":               true,
	"eraser.delete_diagram":               true,
}

func (e *eraserExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !eraserActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Eraser", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "eraser.")
	method := http.MethodGet
	query := url.Values{}
	var body map[string]any
	path := ""

	switch action {
	case "generate_diagram_from_prompt":
		if _, err := providers.ProviderInputString(req.Input, "text"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/render/prompt", req.Input
	case "generate_diagram_from_dsl":
		if _, err := providers.ProviderInputString(req.Input, "code"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "diagramType"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/render/elements"
		body = eraserCompact(map[string]any{
			"theme":        req.Input["theme"],
			"background":   req.Input["background"],
			"imageQuality": req.Input["imageQuality"],
			"fileOptions":  req.Input["fileOptions"],
			"title":        req.Input["title"],
			"elements": []any{map[string]any{
				"type":        "diagram",
				"diagramType": req.Input["diagramType"],
				"code":        req.Input["code"],
			}},
		})
	case "list_files":
		path = "/files"
		for _, key := range []string{"author", "cursor", "folderId", "limit", "sort"} {
			if value := providers.ProviderStringValue(req.Input[key]); value != "" {
				query.Set(key, value)
			}
		}
	case "create_file":
		method, path, body = http.MethodPost, "/files", req.Input
	case "get_file":
		fileID, err := providers.ProviderInputString(req.Input, "fileId")
		if err != nil {
			return nil, err
		}
		path = "/files/" + providers.JSEncode(fileID)
	case "update_file":
		fileID, err := providers.ProviderInputString(req.Input, "fileId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/files/"+providers.JSEncode(fileID)
		body = eraserWithoutIDs(req.Input)
	case "archive_file":
		fileID, err := providers.ProviderInputString(req.Input, "fileId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/files/"+providers.JSEncode(fileID)
	case "list_diagrams":
		fileID, err := providers.ProviderInputString(req.Input, "fileId")
		if err != nil {
			return nil, err
		}
		path = "/files/" + providers.JSEncode(fileID) + "/diagrams"
	case "create_diagram":
		fileID, err := providers.ProviderInputString(req.Input, "fileId")
		if err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "diagramType"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/files/"+providers.JSEncode(fileID)+"/diagrams"
		body = eraserWithoutIDs(req.Input)
	case "get_diagram", "update_diagram", "delete_diagram":
		fileID, err := providers.ProviderInputString(req.Input, "fileId")
		if err != nil {
			return nil, err
		}
		diagramID, err := providers.ProviderInputString(req.Input, "diagramId")
		if err != nil {
			return nil, err
		}
		path = "/files/" + providers.JSEncode(fileID) + "/diagrams/" + providers.JSEncode(diagramID)
		if action == "update_diagram" {
			method, body = http.MethodPut, eraserWithoutIDs(req.Input)
		} else if action == "delete_diagram" {
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, eraserErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Eraser returned invalid JSON."), secret)
	}
	return value, nil
}

func eraserWithoutIDs(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if key != "fileId" && key != "diagramId" {
			out[key] = value
		}
	}
	return out
}

func eraserCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func eraserErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	if message := providers.ProviderOptionalString(object, "message"); message != "" {
		return message
	}
	return providers.ProviderOptionalString(object, "error")
}
