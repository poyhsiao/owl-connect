package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var smarthrSubdomainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

var smarthrAttachmentFields = map[string]bool{
	"profile_image": true, "resume1": true, "resume2": true,
	"identity_card_image1": true, "identity_card_image2": true,
	"address_image": true, "emp_ins_insured_person_number_image": true,
	"basic_pension_number_image": true, "foreign_resident_card_image1": true,
	"foreign_resident_card_image2": true, "handicapped_image": true,
	"student_card_image": true,
}

type smarthrCredential struct {
	APIKey      string `json:"apiKey"`
	Subdomain   string `json:"subdomain"`
	Environment string `json:"environment"`
}

type smarthrExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSmarthrExecutor() *smarthrExecutor {
	return &smarthrExecutor{client: http.DefaultClient}
}

type smarthrListRoute struct {
	path string
	key  string
}

var smarthrListRoutes = map[string]smarthrListRoute{
	"list_employees":               {"crews", "employees"},
	"list_companies":               {"companies", "companies"},
	"list_departments":             {"departments", "departments"},
	"list_employment_types":        {"employment_types", "employmentTypes"},
	"list_custom_fields":           {"crew_custom_field_templates", "customFields"},
	"list_custom_field_groups":     {"crew_custom_field_template_groups", "customFieldGroups"},
	"list_business_establishments": {"biz_establishments", "businessEstablishments"},
	"list_job_titles":              {"job_titles", "jobTitles"},
	"list_grades":                  {"grades", "grades"},
	"list_job_categories":          {"job_categories", "jobCategories"},
	"list_recruitment_types":       {"recruitment_types", "recruitmentTypes"},
	"list_users":                   {"users", "users"},
	"list_employee_input_forms":    {"crew_input_forms", "employeeInputForms"},
	"list_payment_periods":         {"payment_periods", "paymentPeriods"},
	"list_bank_account_settings":   {"bank_account_settings", "bankAccountSettings"},
}

type smarthrGetRoute struct {
	path string
	key  string
	id   string
}

var smarthrGetRoutes = map[string]smarthrGetRoute{
	"get_employee":            {"crews", "employee", "employeeId"},
	"get_department":          {"departments", "department", "departmentId"},
	"get_employment_type":     {"employment_types", "employmentType", "employmentTypeId"},
	"get_job_title":           {"job_titles", "jobTitle", "jobTitleId"},
	"get_grade":               {"grades", "grade", "gradeId"},
	"get_job_category":        {"job_categories", "jobCategory", "jobCategoryId"},
	"get_recruitment_type":    {"recruitment_types", "recruitmentType", "recruitmentTypeId"},
	"get_user":                {"users", "user", "userId"},
	"get_employee_input_form": {"crew_input_forms", "employeeInputForm", "employeeInputFormId"},
	"get_payment_period":      {"payment_periods", "paymentPeriod", "paymentPeriodId"},
}

type smarthrWriteRoute struct {
	path   string
	key    string
	id     string
	method string
	fields []string
}

var smarthrWriteRoutes = map[string]smarthrWriteRoute{
	"create_employment_type":   {"employment_types", "employmentType", "", http.MethodPost, []string{"name", "code"}},
	"update_employment_type":   {"employment_types", "employmentType", "employmentTypeId", http.MethodPatch, []string{"name", "code"}},
	"replace_employment_type":  {"employment_types", "employmentType", "employmentTypeId", http.MethodPut, []string{"name"}},
	"delete_employment_type":   {"employment_types", "employmentType", "employmentTypeId", http.MethodDelete, nil},
	"create_job_title":         {"job_titles", "jobTitle", "", http.MethodPost, []string{"name", "rank", "code"}},
	"update_job_title":         {"job_titles", "jobTitle", "jobTitleId", http.MethodPatch, []string{"name", "rank", "code"}},
	"replace_job_title":        {"job_titles", "jobTitle", "jobTitleId", http.MethodPut, []string{"name", "rank"}},
	"delete_job_title":         {"job_titles", "jobTitle", "jobTitleId", http.MethodDelete, nil},
	"create_grade":             {"grades", "grade", "", http.MethodPost, []string{"name", "rank"}},
	"update_grade":             {"grades", "grade", "gradeId", http.MethodPatch, []string{"name", "rank"}},
	"replace_grade":            {"grades", "grade", "gradeId", http.MethodPut, []string{"name", "rank"}},
	"delete_grade":             {"grades", "grade", "gradeId", http.MethodDelete, nil},
	"create_job_category":      {"job_categories", "jobCategory", "", http.MethodPost, []string{"name"}},
	"update_job_category":      {"job_categories", "jobCategory", "jobCategoryId", http.MethodPatch, []string{"name"}},
	"replace_job_category":     {"job_categories", "jobCategory", "jobCategoryId", http.MethodPut, []string{"name"}},
	"delete_job_category":      {"job_categories", "jobCategory", "jobCategoryId", http.MethodDelete, nil},
	"create_recruitment_type":  {"recruitment_types", "recruitmentType", "", http.MethodPost, []string{"name"}},
	"update_recruitment_type":  {"recruitment_types", "recruitmentType", "recruitmentTypeId", http.MethodPatch, []string{"name"}},
	"replace_recruitment_type": {"recruitment_types", "recruitmentType", "recruitmentTypeId", http.MethodPut, []string{"name"}},
	"delete_recruitment_type":  {"recruitment_types", "recruitmentType", "recruitmentTypeId", http.MethodDelete, nil},
}

var smarthrEmployeeQueryNames = map[string]string{
	"employeeCode":       "emp_code",
	"employmentTypeIds":  "employment_type_id",
	"employmentStatus":   "emp_status",
	"gender":             "gender",
	"sort":               "sort",
	"enteredAtFrom":      "entered_at_from",
	"enteredAtTo":        "entered_at_to",
	"resignedAtFrom":     "resigned_at_from",
	"resignedAtTo":       "resigned_at_to",
	"userIds":            "user_id",
	"departmentIds":      "department_id",
	"positionIds":        "position_id",
	"query":              "q",
	"preferBusinessName": "prefer_business_name",
	"employeeIds":        "id",
	"fields":             "fields",
}

func (e *smarthrExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential smarthrCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SmartHR Connection credential must be JSON with an apiKey and subdomain.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SmartHR Connection credential needs an apiKey.")
	}
	subdomain := strings.ToLower(strings.TrimSpace(credential.Subdomain))
	if !smarthrSubdomainPattern.MatchString(subdomain) {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "subdomain must be a SmartHR tenant subdomain, not a URL")
	}
	environment := strings.ToLower(strings.TrimSpace(credential.Environment))
	if environment == "" {
		environment = "production"
	}
	if environment != "production" && environment != "sandbox" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "environment must be production or sandbox")
	}
	domain := "smarthr.jp"
	if environment == "sandbox" {
		domain = "daruma.space"
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = "https://" + subdomain + "." + domain + "/api"
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "smarthr.")
	method := http.MethodGet
	var path string
	query := url.Values{}
	var body any
	var transform func(any, http.Header, string) (any, error)

	if list, ok := smarthrListRoutes[action]; ok {
		path = "/v1/" + list.path
		page := smarthrIntValue(input["page"], 1)
		perPage := smarthrIntValue(input["perPage"], 10)
		query.Set("page", strconv.Itoa(page))
		query.Set("per_page", strconv.Itoa(perPage))
		if action == "list_employees" {
			for field, upstream := range smarthrEmployeeQueryNames {
				smarthrSetQueryValue(query, upstream, input[field])
			}
		} else {
			smarthrSetQueryValue(query, "embed", input["embed"])
			smarthrSetQueryValue(query, "code", input["code"])
			smarthrSetQueryValue(query, "sort", input["sort"])
		}
		transform = func(payload any, header http.Header, _ string) (any, error) {
			items, ok := payload.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SmartHR list response must be an array.")
			}
			return map[string]any{
				list.key:     items,
				"page":       page,
				"perPage":    perPage,
				"totalCount": smarthrHeaderInt(header.Get("x-total-count")),
				"nextPage":   smarthrNextPage(header.Get("link")),
			}, nil
		}
	} else if get, ok := smarthrGetRoutes[action]; ok {
		id, err := smarthrPathID(input, get.id)
		if err != nil {
			return nil, err
		}
		path = "/v1/" + get.path + "/" + id
		smarthrSetQueryValue(query, "fields", input["fields"])
		smarthrSetQueryValue(query, "embed", input["embed"])
		transform = func(payload any, _ http.Header, _ string) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SmartHR resource response must be an object.")
			}
			return map[string]any{get.key: record}, nil
		}
	} else if write, ok := smarthrWriteRoutes[action]; ok {
		method = write.method
		path = "/v1/" + write.path
		if write.method != http.MethodPost {
			id, err := smarthrPathID(input, write.id)
			if err != nil {
				return nil, err
			}
			path += "/" + id
		}
		if write.method != http.MethodDelete {
			fields := map[string]any{}
			for _, key := range write.fields {
				if value, exists := input[key]; exists {
					fields[key] = value
				}
			}
			body = fields
		}
		transform = func(payload any, _ http.Header, _ string) (any, error) {
			if write.method == http.MethodDelete {
				return map[string]any{"deleted": true}, nil
			}
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SmartHR master data response must be an object.")
			}
			return map[string]any{write.key: record}, nil
		}
	} else {
		switch action {
		case "create_employee", "update_employee":
			creating := action == "create_employee"
			path = "/v1/crews"
			method = http.MethodPost
			if !creating {
				method = http.MethodPatch
				id, err := smarthrPathID(input, "employeeId")
				if err != nil {
					return nil, err
				}
				path += "/" + id
			}
			employee, ok := input["employee"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "employee must be an object")
			}
			prepared, err := e.prepareEmployee(ctx, employee)
			if err != nil {
				return nil, err
			}
			body = prepared
			transform = func(payload any, _ http.Header, _ string) (any, error) {
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "SmartHR employee response must be an object.")
				}
				return map[string]any{"employee": record}, nil
			}
		case "delete_employee", "clear_employee_departments", "invite_employee":
			id, err := smarthrPathID(input, "employeeId")
			if err != nil {
				return nil, err
			}
			path = "/v1/crews/" + id
			switch action {
			case "invite_employee":
				method = http.MethodPut
				path += "/invite"
				body = map[string]any{
					"inviter_user_id":    input["inviterUserId"],
					"crew_input_form_id": input["employeeInputFormId"],
				}
			case "clear_employee_departments":
				method = http.MethodDelete
				path += "/departments"
			default:
				method = http.MethodDelete
			}
			transform = func(any, http.Header, string) (any, error) {
				switch action {
				case "invite_employee":
					return map[string]any{"invited": true}, nil
				case "clear_employee_departments":
					return map[string]any{"cleared": true}, nil
				default:
					return map[string]any{"deleted": true}, nil
				}
			}
		case "discontinue_department":
			id, err := smarthrPathID(input, "departmentId")
			if err != nil {
				return nil, err
			}
			method, path = http.MethodPost, "/v1/departments/"+id+"/discontinue"
			body = map[string]any{"discontinued_date": input["discontinuedDate"]}
			transform = func(any, http.Header, string) (any, error) {
				return map[string]any{"discontinued": true}, nil
			}
		case "create_department", "update_department", "replace_department":
			switch action {
			case "create_department":
				method = http.MethodPost
			case "update_department":
				method = http.MethodPatch
			default:
				method = http.MethodPut
			}
			path = "/v1/departments"
			if action != "create_department" {
				id, err := smarthrPathID(input, "departmentId")
				if err != nil {
					return nil, err
				}
				path += "/" + id
			}
			body = map[string]any{
				"name":       input["name"],
				"code":       input["code"],
				"position":   input["position"],
				"company_id": input["companyId"],
				"parent_id":  input["parentId"],
			}
			transform = func(payload any, _ http.Header, _ string) (any, error) {
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "SmartHR department response must be an object.")
				}
				return map[string]any{"department": record}, nil
			}
		default:
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization": "Bearer " + apiKey,
		"accept":        "application/json",
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Headers:        headers,
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "SmartHR request failed with HTTP " + strconv.Itoa(status)
		}
		var errorRecord map[string]any
		if object, ok := payload.(map[string]any); ok {
			errorRecord = object
		}
		if code, ok, _ := providers.ProviderOptionalNumber(map[string]any{"c": errorRecord["code"]}, "c"); ok && code == 2 {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusUnauthorized, message), apiKey)
		}
		return nil, providers.ProviderUpstreamError(raw, status, apiKey, "SmartHR")
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, apiKey)
	}
	return transform(payload, responseHeader, target)
}

func (e *smarthrExecutor) prepareEmployee(ctx context.Context, employee map[string]any) (map[string]any, error) {
	body := make(map[string]any, len(employee))
	for key, value := range employee {
		body[key] = value
	}
	for field := range smarthrAttachmentFields {
		if value, exists := body[field]; exists {
			payload, err := e.attachmentPayload(ctx, value, "employee."+field)
			if err != nil {
				return nil, err
			}
			body[field] = payload
		}
	}
	if accounts, ok := body["bank_accounts"].([]any); ok {
		withSetting, hasSetting := 0, 0
		for _, entry := range accounts {
			account, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if account["bank_account_setting_id"] != nil {
				withSetting++
			}
			hasSetting++
		}
		if withSetting != 0 && withSetting != hasSetting {
			return nil, contract.Errorf(contract.ErrInvalidInput, "All bank_accounts must either supply bank_account_setting_id or omit it")
		}
		for _, entry := range accounts {
			account, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if value, exists := account["bankbook_image"]; exists {
				payload, err := e.attachmentPayload(ctx, value, "employee.bank_accounts.bankbook_image")
				if err != nil {
					return nil, err
				}
				account["bankbook_image"] = payload
			}
		}
	}
	if fields, ok := body["custom_fields"].([]any); ok {
		for _, entry := range fields {
			field, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if value, exists := field["file"]; exists {
				payload, err := e.attachmentPayload(ctx, value, "employee.custom_fields.file")
				if err != nil {
					return nil, err
				}
				delete(field, "file")
				if payload != nil {
					record, _ := payload.(map[string]any)
					field["value"] = record["content"]
					field["file_name"] = record["file_name"]
				}
			}
		}
	}
	return body, nil
}

func (e *smarthrExecutor) attachmentPayload(ctx context.Context, value any, fieldName string) (any, error) {
	if value == nil {
		return nil, nil
	}
	attachment, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object with fileName and fileUrl.", fieldName)
	}
	fileName, err := providers.ProviderInputString(attachment, "fileName")
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.fileName is required.", fieldName)
	}
	fileURL, err := providers.ProviderInputString(attachment, "fileUrl")
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.fileUrl is required.", fieldName)
	}
	parsed, err := url.Parse(fileURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.fileUrl must be an http or https URL.", fieldName)
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.fileUrl is invalid.", fieldName)
	}
	response, err := providers.ProviderHTTPClient(ctx, client).Do(request)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.fileUrl download failed: %s", fieldName, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.fileUrl download failed with HTTP %d", fieldName, response.StatusCode)
	}
	bytes, err := io.ReadAll(io.LimitReader(response.Body, 10*1024*1024+1))
	if err != nil || len(bytes) > 10*1024*1024 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s.fileUrl exceeds the 10 MB attachment limit.", fieldName)
	}
	return map[string]any{"file_name": fileName, "content": base64.StdEncoding.EncodeToString(bytes)}, nil
}

func smarthrPathID(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must not be a dot path segment", name)
	}
	return providers.JSEncode(value), nil
}

func smarthrIntValue(value any, fallback int) int {
	if number, ok := providers.ProviderInteger(value); ok && number > 0 {
		return number
	}
	return fallback
}

func smarthrSetQueryValue(query url.Values, name string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(name, typed)
		}
	case bool:
		query.Set(name, strconv.FormatBool(typed))
	case int, float64:
		query.Set(name, providers.ProviderStringValue(typed))
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := providers.ProviderStringValue(item); text != "" {
				items = append(items, text)
			}
		}
		if len(items) > 0 {
			query.Set(name, strings.Join(items, ","))
		}
	}
}

func smarthrHeaderInt(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	value, err := strconv.Atoi(trimmed)
	if err != nil || value < 0 {
		return nil
	}
	return value
}

var smarthrLinkParams = regexp.MustCompile(`<([^>]+)>\s*;\s*([^,]+)`)

func smarthrNextPage(link string) any {
	for _, match := range smarthrLinkParams.FindAllStringSubmatch(link, -1) {
		params := strings.ToLower(match[2])
		if strings.Contains(params, "anchor") || !strings.Contains(params, `rel="next"`) && !strings.Contains(params, "rel=next") {
			continue
		}
		target, err := url.Parse(match[1])
		if err != nil {
			continue
		}
		page := target.Query().Get("page")
		value, err := strconv.Atoi(page)
		if err == nil && value > 0 {
			return value
		}
	}
	return nil
}
