package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

type sageHrExecutor struct {
	client  *http.Client
	baseURL string
}

var sageHRSubdomain = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func NewSageHrExecutor() *sageHrExecutor {
	return &sageHrExecutor{client: http.DefaultClient}
}

type sageHrCredential struct {
	APIKey string `json:"apiKey"`
	Domain string `json:"domain"`
}

type sageHrRoute struct {
	path      string
	idKey     string
	objectKey string
	listKey   string
	history   bool
	paged     bool
}

var sageHrRoutes = map[string]sageHrRoute{
	"sage_hr.list_employees":            {path: "/employees", listKey: "employees", history: true, paged: true},
	"sage_hr.get_employee":              {path: "/employees/", idKey: "employeeId", objectKey: "employee", history: true},
	"sage_hr.list_terminated_employees": {path: "/terminated-employees", listKey: "terminatedEmployees", history: true, paged: true},
	"sage_hr.get_terminated_employee":   {path: "/terminated-employees/", idKey: "employeeId", objectKey: "terminatedEmployee"},
	"sage_hr.list_teams":                {path: "/teams", listKey: "teams", paged: true},
	"sage_hr.list_positions":            {path: "/positions", listKey: "positions", paged: true},
	"sage_hr.list_termination_reasons":  {path: "/termination-reasons", listKey: "terminationReasons", paged: true},
	"sage_hr.list_time_off_requests":    {path: "/time-off/requests", listKey: "timeOffRequests", paged: true},
}

func (e *sageHrExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := sageHrRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sage HR Connection has no api_key credential.")
	}
	var credential sageHrCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sage HR Connection credential must be JSON with an apiKey and domain.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	baseURL := e.baseURL
	if baseURL == "" {
		domain := strings.ToLower(strings.TrimSpace(credential.Domain))
		domain = strings.TrimSuffix(domain, ".sage.hr")
		if !sageHRSubdomain.MatchString(domain) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "domain must be a Sage HR subdomain such as acme or acme.sage.hr.")
		}
		baseURL = "https://" + domain + ".sage.hr/api"
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID == "sage_hr.list_time_off_requests" {
		if err := sageHRCheckDateRange(input); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.idKey != "" {
		id, err := providers.ProviderInputString(input, route.idKey)
		if err != nil {
			return nil, err
		}
		path += url.PathEscape(id)
	}
	query := url.Values{}
	if route.paged {
		if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
	}
	if route.history {
		for inputKey, queryKey := range map[string]string{
			"includeTeamHistory":             "include_team_history",
			"includeEmploymentStatusHistory": "include_employment_status_history",
			"includePositionHistory":         "include_position_history",
		} {
			if flag, ok, err := providers.ProviderOptionalBool(input, inputKey); err != nil {
				return nil, err
			} else if ok && flag {
				query.Set(queryKey, "true")
			}
		}
	}
	if req.ActionID == "sage_hr.list_time_off_requests" {
		for _, key := range []string{"from", "to", "employeeId", "status"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				queryKey := key
				if key == "employeeId" {
					queryKey = "employee_id"
				}
				query.Set(queryKey, value)
			}
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(baseURL, path, query),
		Headers: map[string]string{"x-auth-token": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Sage HR"), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if route.listKey == "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Sage HR returned an invalid payload.")
		}
		entity := record
		for _, key := range []string{route.objectKey, route.idKey, "data"} {
			if nested, ok := record[key].(map[string]any); ok {
				entity = nested
				break
			}
		}
		return map[string]any{route.objectKey: entity, "raw": record}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sage HR returned an invalid payload.")
	}
	items, ok := record[route.listKey].([]any)
	if !ok {
		if data, ok := record["data"].([]any); ok {
			items = data
		} else if list, ok := payload.([]any); ok {
			items = list
		} else {
			items = []any{}
		}
	}
	meta := record["meta"]
	if meta == nil {
		meta = record["pagination"]
	}
	if meta == nil {
		meta = map[string]any{}
	}
	return map[string]any{route.listKey: items, "meta": meta, "raw": record}, nil
}

func sageHRCheckDateRange(input map[string]any) error {
	from := providers.ProviderOptionalString(input, "from")
	to := providers.ProviderOptionalString(input, "to")
	if from == "" || to == "" {
		return nil
	}
	fromTime, errFrom := time.Parse("2006-01-02", from)
	toTime, errTo := time.Parse("2006-01-02", to)
	if errFrom != nil || errTo != nil {
		return nil
	}
	days := toTime.Sub(fromTime).Hours() / 24
	if days < 0 {
		return contract.Errorf(contract.ErrInvalidInput, "to must be on or after from.")
	}
	if days >= 65 {
		return contract.Errorf(contract.ErrInvalidInput, "from and to must be less than 65 days apart.")
	}
	return nil
}
