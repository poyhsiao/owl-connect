package productivity

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// talentHRBaseURL is the TalentHR public API root.
const talentHRBaseURL = "https://pubapi.talenthr.io/v1"

// TalentHRExecutor implements the TalentHR employee role action.
type TalentHRExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewTalentHRExecutor() *TalentHRExecutor {
	return &TalentHRExecutor{Client: http.DefaultClient, BaseURL: talentHRBaseURL}
}

func (e *TalentHRExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return talentHRBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *TalentHRExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *TalentHRExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "talenthr.change_employee_role" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "TalentHR", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	employeeID, ok, err := providers.ProviderOptionalInt(req.Input, "employeeId")
	if err != nil {
		return nil, err
	}
	if !ok || employeeID <= 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "employeeId must be a positive integer.")
	}
	role := providers.ProviderOptionalString(req.Input, "role")
	if role != "employee" && role != "hr_manager" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "role must be employee or hr_manager.")
	}

	endpoint := "make-employee"
	if role == "hr_manager" {
		endpoint = "make-hr-manager"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPut,
		URL:    fmt.Sprintf("%s/employees/%d/%s", e.baseURL(), employeeID, endpoint),
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, talentHRErrorMessage(raw))
	}

	payload, err := providers.ProviderJSONObject(raw, "TalentHR")
	if err != nil {
		return nil, err
	}
	data := payload
	if nested, ok := payload["data"].(map[string]any); ok {
		data = nested
	}

	success, ok := data["success"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TalentHR returned an invalid success payload.")
	}
	returnedID, ok := talentHRInteger(data["employee_id"])
	if !ok || returnedID <= 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TalentHR returned an invalid employee_id payload.")
	}

	return map[string]any{
		"success":    success,
		"employeeId": returnedID,
		"role":       role,
		"raw":        payload,
	}, nil
}

func talentHRInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if number != float64(int(number)) {
			return 0, false
		}

		return int(number), true
	default:
		return 0, false
	}
}

func talentHRErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"error", "message"} {
		switch value := record[field].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return value
			}
		case map[string]any:
			if message, ok := value["message"].(string); ok && strings.TrimSpace(message) != "" {
				return message
			}
		}
	}

	return ""
}
