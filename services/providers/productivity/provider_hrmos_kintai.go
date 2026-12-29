package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const hrmosAPIBase = "https://ieyasu.co/api"

type hrmosOperation struct {
	path      string
	method    string
	response  string // list, record, definitions, file
	bodyField string
	aliases   map[string]string
}

type hrmosKintaiExecutor struct {
	client     *http.Client
	baseURL    string // optional test override (includes company prefix)
	upload     providers.TransitUploader
	mu         sync.Mutex
	token      string
	expiresAt  time.Time
	credential string
}

func NewHrmosKintaiExecutor(upload providers.TransitUploader) *hrmosKintaiExecutor {
	return &hrmosKintaiExecutor{client: http.DefaultClient, upload: upload}
}

func (e *hrmosKintaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey string            `json:"apiKey"`
		Values map[string]string `json:"values"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The HRMOS Kintai Connection credential needs an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	company, err := hrmosNormalizeCompany(credential.Values["companyUrl"])
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The HRMOS Kintai Connection needs a valid companyUrl.")
	}
	redact := func(err error) error { return providers.ProviderRedactError(err, apiKey) }

	action := strings.TrimPrefix(req.ActionID, "hrmos_kintai.")
	op, ok := hrmosOperations[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if op.response == "file" && e.upload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HRMOS CSV export requires transit storage.")
	}

	token, err := e.authenticate(ctx, apiKey, company)
	if err != nil {
		return nil, redact(err)
	}

	path := op.path
	query := url.Values{}
	aliases := map[string]string{
		"employeeId": "user_id", "leaveTypeId": "id", "prefectureId": "prefectural_id",
		"stampType": "stamp_type", "employeeNumbers": "number", "statuses": "status",
	}
	for k, v := range op.aliases {
		aliases[k] = v
	}
	for name, value := range req.Input {
		if value == nil || name == op.bodyField {
			continue
		}
		upstream := aliases[name]
		if upstream == "" {
			upstream = name
		}
		marker := "{" + upstream + "}"
		if strings.Contains(path, marker) {
			path = strings.ReplaceAll(path, marker, providers.JSEncode(hrmosStringValue(value)))
			continue
		}
		if name == "employeeNumbers" {
			if items, ok := value.([]any); ok {
				for _, item := range items {
					query.Add("number", providers.ProviderStringValue(item))
				}
				continue
			}
		}
		switch typed := value.(type) {
		case string:
			query.Set(upstream, typed)
		case int:
			query.Set(upstream, strconv.Itoa(typed))
		case float64:
			query.Set(upstream, providers.ProviderStringValue(typed))
		case bool:
			query.Set(upstream, strconv.FormatBool(typed))
		case []any:
			parts := make([]string, 0, len(typed))
			for _, item := range typed {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			query.Set(upstream, strings.Join(parts, ","))
		}
	}

	base := e.baseURL
	if base == "" {
		base = hrmosAPIBase + "/" + company + "/v1"
	}
	target := strings.TrimRight(base, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	accept, maxBytes := "application/json", int64(providers.ProviderMaxResponseBytes)
	if op.response == "file" {
		accept, maxBytes = "text/csv", 64<<20
	}
	headers := map[string]string{"Authorization": "Token " + token, "Accept": accept, "Content-Type": "application/json"}
	var body any
	if op.bodyField != "" {
		body = req.Input[op.bodyField]
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: op.method, URL: target, Body: body,
		Headers: headers, ResponseHeader: &responseHeader, MaxResponseBytes: maxBytes,
	})
	if err != nil {
		return nil, redact(err)
	}
	if status == http.StatusUnauthorized {
		e.mu.Lock()
		if e.credential == apiKey {
			e.token, e.expiresAt, e.credential = "", time.Time{}, ""
		}
		e.mu.Unlock()
	}
	if status < 200 || status >= 300 {
		return nil, redact(hrmosStatusError(status, providers.APIKeyErrorMessage(raw, status)))
	}

	if op.response == "file" {
		contentType := responseHeader.Get("Content-Type")
		if strings.Contains(contentType, "text/html") || strings.Contains(contentType, "application/json") {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HRMOS Kintai returned a non-CSV export response.")
		}
		if len(raw) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HRMOS Kintai returned an empty CSV export.")
		}
		if contentType == "" {
			contentType = "text/csv"
		}
		name := "hrmos-" + strings.TrimPrefix(action, "export_") + "-" + providers.ProviderOptionalString(req.Input, "year") + ".csv"
		record, err := e.upload(ctx, req.Token, name, raw, contentType)
		if err != nil {
			return nil, err
		}
		return map[string]any{"file": map[string]any{
			"fileId": strconv.FormatInt(record.ID, 10), "downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes": len(raw), "name": name, "mimeType": contentType,
		}}, nil
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, redact(err)
	}
	switch op.response {
	case "record":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HRMOS Kintai operation response must be an object.")
		}
		return map[string]any{"record": object}, nil
	case "definitions":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HRMOS Kintai definitions must be an object.")
		}
		if _, ok := object["items"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HRMOS Kintai definitions must include items.")
		}
		return object, nil
	default:
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HRMOS Kintai list response must be an array.")
		}
		page, _, _ := providers.ProviderOptionalInt(req.Input, "page")
		if page < 1 {
			page = 1
		}
		headerInt := func(name string) any {
			value, err := strconv.Atoi(responseHeader.Get(name))
			if err != nil || value < 0 {
				return nil
			}
			return value
		}
		var nextPage any
		if total, ok := headerInt("X-Total-Page").(int); ok && page < total {
			nextPage = page + 1
		}
		return map[string]any{
			"items": items, "page": page,
			"totalCount": headerInt("X-Total-Count"), "totalPages": headerInt("X-Total-Page"),
			"nextPage": nextPage, "useHourHoliday": responseHeader.Get("X-Use-Hour-Holiday"),
		}, nil
	}
}

func (e *hrmosKintaiExecutor) authenticate(ctx context.Context, apiKey, company string) (string, error) {
	e.mu.Lock()
	if e.token != "" && e.credential == apiKey && time.Now().Before(e.expiresAt) {
		token := e.token
		e.mu.Unlock()
		return token, nil
	}
	e.mu.Unlock()

	base := e.baseURL
	if base == "" {
		base = hrmosAPIBase + "/" + company + "/v1"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(base, "/") + "/authentication/token",
		Headers: map[string]string{
			"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey)),
			"Content-Type":  "application/json",
		},
	})
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", providers.ProviderStatusError(status, providers.APIKeyErrorMessage(raw, status))
	}
	object, err := providers.ProviderJSONObject(raw, "HRMOS Kintai token")
	if err != nil {
		return "", err
	}
	token, _ := object["token"].(string)
	expiresAt, err := time.Parse(time.RFC3339, providers.ProviderOptionalString(object, "expired_at"))
	if token == "" || err != nil || !expiresAt.After(time.Now()) {
		return "", contract.Errorf(contract.ErrProviderRequest, "HRMOS Kintai returned an invalid or expired token.")
	}
	buffer := time.Minute
	if remaining := time.Until(expiresAt) / 2; remaining < buffer {
		buffer = remaining
	}
	e.mu.Lock()
	e.token, e.expiresAt, e.credential = token, expiresAt.Add(-buffer), apiKey
	e.mu.Unlock()

	return token, nil
}

func hrmosStringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case float64:
		return providers.ProviderStringValue(typed)
	default:
		return ""
	}
}

func hrmosNormalizeCompany(value string) (string, error) {
	company := strings.TrimSpace(value)
	if strings.HasPrefix(company, "https://") {
		parsed, err := url.Parse(company)
		if err != nil || parsed.Host != "ieyasu.co" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "companyUrl must be an HRMOS login URL on https://ieyasu.co")
		}
		company = strings.Trim(parsed.Path, "/")
		company = strings.TrimSuffix(company, "/login")
	}
	for _, r := range company {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return "", contract.Errorf(contract.ErrInvalidInput, "companyUrl must be the company slug or its https://ieyasu.co login URL")
		}
	}
	if company == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "companyUrl is required")
	}

	return company, nil
}

func hrmosStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}

	return providers.ProviderStatusError(status, message)
}

var hrmosOperations = map[string]hrmosOperation{
	"list_employees":                         {path: "/users", method: "GET", response: "list"},
	"list_departments":                       {path: "/departments", method: "GET", response: "list"},
	"list_employment_types":                  {path: "/employments", method: "GET", response: "list"},
	"list_workplaces":                        {path: "/lodgments", method: "GET", response: "list"},
	"list_work_segments":                     {path: "/segments", method: "GET", response: "list"},
	"list_leave_types":                       {path: "/paid_holidays", method: "GET", response: "list"},
	"list_daily_attendance":                  {path: "/work_outputs/daily/{day}", method: "GET", response: "list"},
	"list_monthly_attendance":                {path: "/work_outputs/monthly/{month}", method: "GET", response: "list"},
	"list_monthly_reports":                   {path: "/work_output_months/monthly/{month}", method: "GET", response: "list"},
	"list_daily_stamp_logs":                  {path: "/stamp_logs/daily/{day}", method: "GET", response: "list"},
	"list_employee_stamp_logs":               {path: "/stamp_logs/user/{user_id}", method: "GET", response: "list"},
	"list_employee_leave_history":            {path: "/paid_holidays/{id}/users/{user_id}/year/{year}", method: "GET", response: "list"},
	"list_daily_attendance_differences":      {path: "/work_output_diffs/daily/{day}", method: "GET", response: "list"},
	"list_monthly_attendance_differences":    {path: "/work_output_diffs/monthly/{month}", method: "GET", response: "list", aliases: map[string]string{"employeeId": "user_id"}},
	"list_daily_time_band_totals":            {path: "/work_output_original_aggregates/daily/{month}", method: "GET", response: "list", aliases: map[string]string{"employeeId": "user_id", "timeBandId": "original_aggregate_id"}},
	"list_monthly_time_band_totals":          {path: "/work_output_original_aggregates/monthly/{month}", method: "GET", response: "list", aliases: map[string]string{"employeeId": "user_id", "timeBandId": "original_aggregate_id"}},
	"get_monthly_report_definitions":         {path: "/work_output_months/work_report_definitions", method: "GET", response: "definitions"},
	"list_monthly_report_values":             {path: "/work_output_months/monthly/{month}/work_report", method: "GET", response: "list", aliases: map[string]string{"employeeNumbers": "number", "statuses": "status"}},
	"get_time_band_report_definitions":       {path: "/work_output_original_aggregates/work_report_definitions", method: "GET", response: "definitions"},
	"list_time_band_report_values":           {path: "/work_output_original_aggregates/monthly/{month}/work_report", method: "GET", response: "list"},
	"list_prefectures":                       {path: "/prefecturals", method: "GET", response: "list"},
	"update_attendance":                      {path: "/work", method: "PUT", response: "record", bodyField: "data"},
	"upsert_external_attendance":             {path: "/work/other_systems", method: "POST", response: "record", bodyField: "data"},
	"upsert_employee":                        {path: "/users", method: "POST", response: "record", bodyField: "data"},
	"create_stamp":                           {path: "/stamp_logs", method: "POST", response: "record", bodyField: "data"},
	"export_dependent_declaration":           {path: "/nnc/reports/{year}/fuyo_shinkoku_csv", method: "GET", response: "file"},
	"export_next_year_dependent_declaration": {path: "/nnc/reports/{year}/fuyo_shinkoku_rainen_csv", method: "GET", response: "file"},
	"export_insurance_deduction_declaration": {path: "/nnc/reports/{year}/hokenryo_shinkoku_csv", method: "GET", response: "file"},
	"export_income_deduction_declaration":    {path: "/nnc/reports/{year}/kihaisho_shinkoku_csv", method: "GET", response: "file"},
	"export_housing_loan_declaration":        {path: "/nnc/reports/{year}/jutaku_loan_shinkoku_csv", method: "GET", response: "file"},
	"export_previous_employment_withholding": {path: "/nnc/reports/{year}/zenshoku_gensen_choshuhyo_csv", method: "GET", response: "file"},
	"list_contracts":                         {path: "/deal_contracts", method: "GET", response: "list", aliases: map[string]string{"employeeId": "user_id", "partnerId": "business_partner_id"}},
	"create_contract":                        {path: "/deal_contracts", method: "POST", response: "record", bodyField: "data"},
	"update_contract":                        {path: "/deal_contracts/{id}", method: "PUT", response: "record", aliases: map[string]string{"contractId": "id"}, bodyField: "data"},
	"delete_contract":                        {path: "/deal_contracts/{id}", method: "DELETE", response: "record", aliases: map[string]string{"contractId": "id"}},
	"list_business_partners":                 {path: "/business_partners", method: "GET", response: "list", aliases: map[string]string{"partnerId": "id", "closeOut": "close_out"}},
	"create_business_partner":                {path: "/business_partners", method: "POST", response: "record", bodyField: "data"},
	"update_business_partner":                {path: "/business_partners/{id}", method: "PUT", response: "record", aliases: map[string]string{"partnerId": "id"}, bodyField: "data"},
	"delete_business_partner":                {path: "/business_partners/{id}", method: "DELETE", response: "record", aliases: map[string]string{"partnerId": "id"}},
	"list_partner_contacts":                  {path: "/business_partners/{business_partner_id}/business_partner_users", method: "GET", response: "list", aliases: map[string]string{"partnerId": "business_partner_id"}},
	"create_partner_contact":                 {path: "/business_partners/{business_partner_id}/business_partner_users", method: "POST", response: "record", aliases: map[string]string{"partnerId": "business_partner_id"}, bodyField: "data"},
	"update_partner_contact":                 {path: "/business_partners/{business_partner_id}/business_partner_users/{id}", method: "PUT", response: "record", aliases: map[string]string{"partnerId": "business_partner_id", "contactId": "id"}, bodyField: "data"},
	"delete_partner_contact":                 {path: "/business_partners/{business_partner_id}/business_partner_users/{id}", method: "DELETE", response: "record", aliases: map[string]string{"partnerId": "business_partner_id", "contactId": "id"}},
}
