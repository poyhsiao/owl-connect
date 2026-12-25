package devtools

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
)

// blazeMeterServiceVirtualizationExecutor implements the BlazeMeter Service
// Virtualization service mock template actions.
type blazeMeterServiceVirtualizationExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBlazeMeterServiceVirtualizationExecutor() *blazeMeterServiceVirtualizationExecutor {
	return &blazeMeterServiceVirtualizationExecutor{client: http.DefaultClient, baseURL: blazeMeterAPIBaseURL}
}

func (e *blazeMeterServiceVirtualizationExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	request := blazeMeterRequest{strict: true, headers: map[string]string{"content-type": "application/json"}}
	switch req.ActionID {
	case "blaze_meter_service_virtualization.list_service_mock_templates":
		workspaceID, _, err := blazeMeterPositiveInt(req.Input, "workspaceId", true)
		if err != nil {
			return nil, err
		}
		request.path = "/workspaces/" + strconv.Itoa(workspaceID) + "/service-mock-templates"
	case "blaze_meter_service_virtualization.get_service_mock_template":
		workspaceID, templateID, err := blazeMeterServiceMockTemplateIDs(req.Input)
		if err != nil {
			return nil, err
		}
		request.path = "/workspaces/" + strconv.Itoa(workspaceID) + "/service-mock-templates/" + strconv.Itoa(templateID)
	case "blaze_meter_service_virtualization.update_service_mock_template":
		workspaceID, templateID, err := blazeMeterServiceMockTemplateIDs(req.Input)
		if err != nil {
			return nil, err
		}
		body, err := blazeMeterServiceMockTemplateBody(req.Input)
		if err != nil {
			return nil, err
		}
		request.method = http.MethodPut
		request.path = "/workspaces/" + strconv.Itoa(workspaceID) + "/service-mock-templates/" + strconv.Itoa(templateID)
		request.body = body
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	credential, err := readBlazeMeterCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	return blazeMeterCall(ctx, e.client, e.baseURL, credential, request)
}

func blazeMeterServiceMockTemplateIDs(input map[string]any) (int, int, error) {
	workspaceID, _, err := blazeMeterPositiveInt(input, "workspaceId", true)
	if err != nil {
		return 0, 0, err
	}
	templateID, _, err := blazeMeterPositiveInt(input, "templateId", true)
	if err != nil {
		return 0, 0, err
	}

	return workspaceID, templateID, nil
}

func blazeMeterServiceMockTemplateBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	if text, ok, err := blazeMeterOptionalNonEmptyString(input, "name"); err != nil {
		return nil, err
	} else if ok {
		body["name"] = text
	}
	if text, ok, err := blazeMeterOptionalNonEmptyString(input, "description"); err != nil {
		return nil, err
	} else if ok {
		body["description"] = text
	}
	if value, ok, err := blazeMeterNonNegativeInt(input, "thinkTime", false); err != nil {
		return nil, err
	} else if ok {
		body["thinkTime"] = value
	}
	if text, ok, err := blazeMeterOptionalNonEmptyString(input, "liveSystemHost"); err != nil {
		return nil, err
	} else if ok {
		if !strings.HasPrefix(text, "http://") && !strings.HasPrefix(text, "https://") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "liveSystemHost must start with http:// or https://.")
		}
		body["liveSystemHost"] = text
	}
	if value, ok, err := blazeMeterPositiveInt(input, "liveSystemPort", false); err != nil {
		return nil, err
	} else if ok {
		body["liveSystemPort"] = value
	}
	if text, ok, err := blazeMeterOptionalEnum(input, "endpointPreference", []string{"HTTP", "HTTPS"}); err != nil {
		return nil, err
	} else if ok {
		body["endpointPreference"] = text
	}
	if text, ok, err := blazeMeterOptionalEnum(input, "noMatchingRequestPreference", []string{"return404", "bypasslive"}); err != nil {
		return nil, err
	} else if ok {
		body["noMatchingRequestPreference"] = text
	}
	if len(body) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "At least one service mock template field is required.")
	}

	return body, nil
}

func NewBlazeMeterServiceVirtualizationProxy() *blazeMeterProxy {
	return &blazeMeterProxy{}
}
