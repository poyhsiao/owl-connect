package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// whoGhoExecutor implements the WHO Global Health Observatory OData API.
type whoGhoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWhoGhoExecutor() *whoGhoExecutor {
	return &whoGhoExecutor{client: http.DefaultClient, baseURL: "https://ghoapi.azureedge.net/api"}
}

func (e *whoGhoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, filter, err := whoGhoQuery(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	top := 100
	if value, ok, err := providers.ProviderOptionalInt(req.Input, "top"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 || value > 1000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "top must be between 1 and 1000.")
		}
		top = value
	}
	query := url.Values{"$top": {strconv.Itoa(top)}}
	if skip, ok, err := providers.ProviderOptionalInt(req.Input, "skip"); err != nil {
		return nil, err
	} else if ok {
		if skip < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "skip must not be negative.")
		}
		query.Set("$skip", strconv.Itoa(skip))
	}
	if filter != "" {
		query.Set("$filter", filter)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/" + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := whoGhoErrorMessage(raw, status)
		userSelected := req.ActionID == "who_gho.list_dimension_values" || req.ActionID == "who_gho.get_indicator_data"
		if status == http.StatusBadRequest || (status == http.StatusNotFound && userSelected) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	payload, err := providers.ProviderJSONObject(raw, "WHO GHO")
	if err != nil {
		return nil, err
	}
	items, ok := payload["value"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WHO GHO response is missing the OData value array")
	}

	return map[string]any{"items": items, "count": len(items)}, nil
}

func whoGhoQuery(actionID string, input map[string]any) (string, string, error) {
	switch actionID {
	case "who_gho.list_dimensions":
		return "Dimension", "", nil
	case "who_gho.list_dimension_values":
		code, err := whoGhoCode(input["dimensionCode"], "dimensionCode")
		if err != nil {
			return "", "", err
		}

		return "DIMENSION/" + code + "/DimensionValues", "", nil
	case "who_gho.search_indicators":
		query, _ := input["query"].(string)
		if query == "" {
			return "Indicator", "", nil
		}
		escaped := strings.ReplaceAll(query, "'", "''")
		if input["exactMatch"] == true {
			return "Indicator", "IndicatorName eq '" + escaped + "'", nil
		}

		return "Indicator", "contains(IndicatorName,'" + escaped + "')", nil
	case "who_gho.get_indicator_data":
		code, err := whoGhoCode(input["indicatorCode"], "indicatorCode")
		if err != nil {
			return "", "", err
		}
		filter, err := whoGhoIndicatorFilter(input)

		return code, filter, err
	default:
		return "", "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

// whoGhoFilterFields are the observation dimensions the upstream schema
// allows in filters.
var whoGhoFilterFields = map[string]bool{
	"SpatialDimType": true, "SpatialDim": true, "ParentLocationCode": true,
	"TimeDimType": true,
	"Dim1Type":    true, "Dim1": true,
	"Dim2Type": true, "Dim2": true,
	"Dim3Type": true, "Dim3": true,
	"DataSourceDimType": true, "DataSourceDim": true,
}

func whoGhoIndicatorFilter(input map[string]any) (string, error) {
	clauses := make([]string, 0)
	if filters, ok := input["filters"].([]any); ok {
		for _, candidate := range filters {
			filter, ok := candidate.(map[string]any)
			if !ok {
				continue
			}
			field, _ := filter["field"].(string)
			if !whoGhoFilterFields[field] {
				return "", contract.Errorf(contract.ErrInvalidInput, "filters[].field must be a known dimension field.")
			}
			operator, _ := filter["operator"].(string)
			if operator != "eq" && operator != "ne" {
				return "", contract.Errorf(contract.ErrInvalidInput, "filters[].operator must be eq or ne.")
			}
			value := "null"
			if text, ok := filter["value"].(string); ok {
				value = "'" + strings.ReplaceAll(text, "'", "''") + "'"
			}
			clauses = append(clauses, field+" "+operator+" "+value)
		}
	}

	startYear, hasStart, err := providers.ProviderOptionalInt(input, "startYear")
	if err != nil {
		return "", err
	}
	endYear, hasEnd, err := providers.ProviderOptionalInt(input, "endYear")
	if err != nil {
		return "", err
	}
	if hasStart && hasEnd && startYear > endYear {
		return "", contract.Errorf(contract.ErrInvalidInput, "startYear must be less than or equal to endYear")
	}
	if hasStart {
		clauses = append(clauses, "TimeDim ge "+strconv.Itoa(startYear))
	}
	if hasEnd {
		clauses = append(clauses, "TimeDim le "+strconv.Itoa(endYear))
	}

	return strings.Join(clauses, " and "), nil
}

func whoGhoCode(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}
	for _, character := range text {
		allowed := character == '_' ||
			(character >= '0' && character <= '9') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= 'a' && character <= 'z')
		if !allowed {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s may contain only letters, numbers, and underscores", field)
		}
	}

	return url.PathEscape(text), nil
}

func whoGhoErrorMessage(raw []byte, status int) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "WHO GHO request failed with status " + http.StatusText(status)
	}
	if payload, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := payload.(map[string]any); ok {
			if nested, ok := object["error"].(map[string]any); ok {
				if message, _ := nested["message"].(string); message != "" {
					return message
				}
			}
		}
	}

	return text
}
