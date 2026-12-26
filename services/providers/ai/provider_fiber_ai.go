package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fiberAiDefaultBaseURL = "https://api.fiber.ai"

type fiberAiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFiberAiExecutor() *fiberAiExecutor {
	return &fiberAiExecutor{client: http.DefaultClient, baseURL: fiberAiDefaultBaseURL}
}

var fiberAiEnumPaths = map[string]string{
	"accelerators":   "/v1/enums/accelerators",
	"flight_regions": "/v1/enums/flight-regions",
	"industries":     "/v1/enums/industries",
	"languages":      "/v1/enums/languages",
	"metro_areas":    "/v1/enums/metro-areas",
	"naics_codes":    "/v1/enums/naics-codes",
	"regions":        "/v1/enums/regions",
	"skills":         "/v1/enums/skills",
	"subdivisions":   "/v1/enums/subdivisions",
	"tags":           "/v1/enums/tags",
	"technologies":   "/v1/enums/technologies",
	"time_zones":     "/v1/enums/time-zones",
}

func (e *fiberAiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fiber AI", providers.APIKeyQuery("apiKey"))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "fiber_ai.get_org_credits":
		path = "/v1/get-org-credits"
	case "fiber_ai.get_rate_limits":
		path = "/v1/rate-limits"
	case "fiber_ai.list_enum_values":
		enumType := providers.ProviderOptionalString(req.Input, "enumType")
		enumPath, ok := fiberAiEnumPaths[enumType]
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "enumType is invalid.")
		}
		path = enumPath
		if enumType == "subdivisions" {
			if code := providers.ProviderOptionalString(req.Input, "countryCode"); code != "" {
				query.Set("countryCode", strings.ToUpper(code))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query.Set("apiKey", auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(fiberAiErrorMessage(value), secret))
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Fiber AI returned a non-object response.")
	}
	output, ok := record["output"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Fiber AI response is missing output.")
	}
	chargeInfo, ok := record["chargeInfo"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Fiber AI response is missing chargeInfo.")
	}
	warnings := record["warnings"]
	if warnings != nil {
		list, isList := warnings.([]any)
		if !isList {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fiber AI response has invalid warnings.")
		}
		for _, item := range list {
			if _, isObject := item.(map[string]any); !isObject {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Fiber AI response has invalid warnings.")
			}
		}
	}
	advice := []string{}
	if rawAdvice := record["advice"]; rawAdvice != nil {
		list, isList := rawAdvice.([]any)
		if !isList {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fiber AI response has invalid advice.")
		}
		for _, item := range list {
			text, isString := item.(string)
			if !isString {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Fiber AI response has invalid advice.")
			}
			advice = append(advice, text)
		}
	}

	return map[string]any{
		"output":     output,
		"chargeInfo": chargeInfo,
		"warnings":   warnings,
		"advice":     advice,
		"raw":        record,
	}, nil
}

func fiberAiErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}
