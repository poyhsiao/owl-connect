package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sansanBaseURL = "https://api.sansan.com/v6.0"

var (
	sansanUserColumns       = []string{"TempId", "UserUuid", "DepartmentId", "UserId", "UserName", "AlternativeName", "Email", "SubEmail", "EffectiveDateFrom", "Culture", "MailFormat", "SamlNameId", "UserType", "CanUpdateData", "DataDownloadPrivilege", "EmailDeliveryPrivilege", "SalesforceIntegrationPrivilege", "DealPrivilege", "ApiIntegrationPrivilege", "UsageStatisticsPrivilege", "OrganizationTreeDownloadPrivilege", "DeleteFlag"}
	sansanDepartmentColumns = []string{"TempId", "DepartmentId", "DepartmentName", "DepartmentNamePhonetic", "ParentDepartmentId", "Order", "DeleteFlag"}
	sansanImportStates      = map[float64]string{0: "queued", 1: "running", 2: "completed", 9: "failed"}
)

type sansanExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewSansanExecutor(upload providers.TransitUploader) *sansanExecutor {
	return &sansanExecutor{client: http.DefaultClient, baseURL: sansanBaseURL, upload: upload}
}

func (e *sansanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Sansan", providers.APIKeyHeader("X-Sansan-Api-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	s := sansanSession{executor: e, ctx: ctx, req: req, secret: secret, input: input}
	switch req.ActionID {
	// Read actions.
	case "sansan.get_current_user":
		return s.call(http.MethodGet, "/me", nil, nil, false)
	case "sansan.list_business_cards":
		return s.queryPage("/bizCards", input)
	case "sansan.search_business_cards":
		return s.queryPage("/bizCards/search", input)
	case "sansan.get_business_card":
		return s.withPathID("/bizCards/{id}", "businessCardId", func(path string, query url.Values) (any, error) {
			return s.call(http.MethodGet, path, query, nil, false)
		})
	case "sansan.get_person":
		return s.withPathID("/persons/{id}", "personId", func(path string, query url.Values) (any, error) {
			return s.call(http.MethodGet, path, query, nil, false)
		})
	case "sansan.list_business_card_tags":
		return s.withPathID("/bizCards/{id}/tags", "businessCardId", func(path string, query url.Values) (any, error) {
			return s.callPage(http.MethodGet, path, query, nil)
		})
	case "sansan.list_tags":
		return s.queryPage("/tags", input)
	case "sansan.list_contact_reports":
		return s.queryPage("/reports", input)

	// Admin actions.
	case "sansan.list_departments":
		return s.queryPage("/admin/departments", input)
	case "sansan.get_department_access_control":
		return s.withPathID("/admin/accessControl/department/{id}/pattern", "departmentId", func(path string, query url.Values) (any, error) {
			return s.call(http.MethodGet, path, nil, nil, false)
		})
	case "sansan.set_department_access_control":
		if _, err := providers.ProviderInputString(input, "aclPatternId"); err != nil {
			return nil, err
		}
		return s.withPathID("/admin/accessControl/department/{id}/pattern", "departmentId", func(path string, _ url.Values) (any, error) {
			return s.callChange(http.MethodPut, path, map[string]any{"aclPatternId": input["aclPatternId"]})
		})
	case "sansan.list_access_control_patterns":
		return s.queryPage("/admin/accessControl/pattern", input)
	case "sansan.create_access_control_pattern":
		if _, err := providers.ProviderInputString(input, "aclPatternName"); err != nil {
			return nil, err
		}
		if err := sansanValidateDetails(input["details"]); err != nil {
			return nil, err
		}
		return s.call(http.MethodPost, "/admin/accessControl/pattern", nil, input, false)
	case "sansan.update_access_control_pattern":
		if err := sansanValidateDetails(input["details"]); err != nil {
			return nil, err
		}
		body := sansanOmit(input, "patternId")
		return s.withPathID("/admin/accessControl/pattern/{id}", "patternId", func(path string, _ url.Values) (any, error) {
			return s.callChange(http.MethodPut, path, body)
		})
	case "sansan.delete_access_control_pattern":
		return s.withPathID("/admin/accessControl/pattern/{id}", "patternId", func(path string, _ url.Values) (any, error) {
			return s.callChange(http.MethodDelete, path, nil)
		})
	case "sansan.get_default_email_client":
		return s.callSettings(http.MethodGet, nil)
	case "sansan.set_default_email_client":
		if _, err := providers.ProviderInputString(input, "emailClient"); err != nil {
			return nil, err
		}
		return s.callSettings(http.MethodPut, input)

	// Business actions.
	case "sansan.create_business_card":
		for _, key := range []string{"companyName", "firstName", "lastName"} {
			if strings.TrimSpace(providers.ProviderOptionalString(input, key)) != "" {
				path := "/bizCards"
				if input["ownerUserId"] != nil {
					path = "/admin/import/bizCards"
				}
				return s.call(http.MethodPost, path, nil, input, false)
			}
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "A non-empty companyName, firstName, or lastName is required.")
	case "sansan.create_contact_report":
		for _, key := range []string{"startTime", "endTime"} {
			value, err := providers.ProviderInputString(input, key)
			if err != nil {
				return nil, err
			}
			if !sansanZeroSeconds(value) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must have zero seconds.", key)
			}
		}
		path := "/reports"
		if input["ownerUserId"] != nil {
			path = "/admin/import/reports"
		}
		return s.call(http.MethodPost, path, nil, input, false)
	case "sansan.upload_business_card_image":
		return s.uploadBusinessCardImage()
	case "sansan.get_business_card_image":
		return s.getBusinessCardImage()

	// Organization import/export actions.
	case "sansan.export_organization_departments":
		return s.exportOrganization("departments")
	case "sansan.export_organization_users":
		return s.exportOrganization("users")
	case "sansan.check_organization_import":
		return s.importOrganization("/organization/check", false)
	case "sansan.submit_organization_import":
		return s.importOrganization("/organization/jobs", true)
	case "sansan.get_organization_import_status":
		return s.getImportStatus()
	case "sansan.get_organization_import_result":
		return s.getImportResult()
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

type sansanSession struct {
	executor *sansanExecutor
	ctx      context.Context
	req      contract.ExecuteRequest
	secret   string
	input    map[string]any
}

func (s *sansanSession) call(method, path string, query url.Values, body any, allowEmpty bool) (any, error) {
	target := strings.TrimRight(s.executor.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"X-Sansan-Api-Key": s.secret,
		"accept":           "application/json, text/csv, image/jpeg",
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(s.ctx, s.executor.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, s.secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(sansanUpstreamError(raw, status), s.secret)
	}
	if allowEmpty && len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, s.secret)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Sansan response must be an object."), s.secret)
	}
	return record, nil
}

func (s *sansanSession) callPage(method, path string, query url.Values, body any) (any, error) {
	value, err := s.call(method, path, query, body, false)
	if err != nil {
		return nil, err
	}
	return sansanNormalizePage(value.(map[string]any))
}

func (s *sansanSession) queryPage(path string, input map[string]any) (any, error) {
	query := sansanQuery(path, input)
	if token := providers.ProviderOptionalString(input, "nextPageToken"); token != "" {
		query = url.Values{"nextPageToken": {token}}
	}
	return s.callPage(http.MethodGet, path, query, nil)
}

func (s *sansanSession) withPathID(template, field string, fn func(string, url.Values) (any, error)) (any, error) {
	value, err := providers.ProviderInputString(s.input, field)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(value)
	if id == "" || id == "." || id == ".." {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty resource ID.", field)
	}
	path := strings.Replace(template, "{id}", url.PathEscape(id), 1)
	query := sansanQuery(template, sansanOmit(s.input, field))
	return fn(path, query)
}

func sansanQuery(path string, input map[string]any) url.Values {
	query := url.Values{}
	for key, value := range input {
		if value == nil {
			continue
		}
		switch typed := value.(type) {
		case []any:
			param := key
			if key == "tagIds" {
				param = "tagId[]"
			} else if path == "/reports" {
				param = key + "[]"
			}
			for _, item := range typed {
				query.Add(param, providers.ProviderStringOrEmpty(item))
			}
		case []string:
			param := key
			if key == "tagIds" {
				param = "tagId[]"
			} else if path == "/reports" {
				param = key + "[]"
			}
			for _, item := range typed {
				query.Add(param, item)
			}
		default:
			query.Set(key, providers.ProviderStringOrEmpty(value))
		}
	}
	return query
}

func sansanNormalizePage(record map[string]any) (any, error) {
	data, ok := record["data"].([]any)
	hasMore, moreOK := record["hasMore"].(bool)
	if !ok || !moreOK {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sansan list response is missing data or hasMore.")
	}
	next := providers.ProviderOptionalString(record, "nextPageToken")
	result := make(map[string]any, len(record))
	for k, v := range record {
		result[k] = v
	}
	result["data"] = data
	result["hasMore"] = hasMore
	if next == "" {
		result["nextPageToken"] = nil
	} else {
		result["nextPageToken"] = next
	}
	return result, nil
}

func (s *sansanSession) callChange(method, path string, body any) (any, error) {
	_, data, err := s.callRaw(method, path, nil, body, true)
	if err != nil {
		return nil, err
	}
	var parsed any
	if len(strings.TrimSpace(string(data))) > 0 {
		parsed, err = providers.ProviderJSONValue(data)
		if err != nil {
			return nil, providers.ProviderRedactError(err, s.secret)
		}
	}
	return map[string]any{"success": true, "data": parsed}, nil
}

func (s *sansanSession) callSettings(method string, body any) (any, error) {
	_, data, err := s.callRaw(method, "/organizationSettings/emailClient", nil, body, method == http.MethodGet)
	if err != nil {
		return nil, err
	}
	var parsed any
	if len(strings.TrimSpace(string(data))) > 0 {
		parsed, err = providers.ProviderJSONValue(data)
		if err != nil {
			return nil, providers.ProviderRedactError(err, s.secret)
		}
	}
	return map[string]any{"settings": parsed}, nil
}

func (s *sansanSession) callRaw(method, path string, query url.Values, body any, allowEmpty bool) (int, []byte, error) {
	target := strings.TrimRight(s.executor.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"X-Sansan-Api-Key": s.secret,
		"accept":           "application/json, text/csv, image/jpeg",
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(s.ctx, s.executor.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return 0, nil, providers.ProviderRedactError(err, s.secret)
	}
	if status < 200 || status >= 300 {
		return 0, nil, providers.ProviderRedactError(sansanUpstreamError(raw, status), s.secret)
	}
	return status, raw, nil
}

func (s *sansanSession) callMultipart(method, path string, query url.Values, body *providers.MultipartBody) ([]byte, error) {
	target := strings.TrimRight(s.executor.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"X-Sansan-Api-Key": s.secret,
		"accept":           "application/json, text/csv, image/jpeg",
	}
	raw, status, err := providers.DoProviderCall(s.ctx, s.executor.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Multipart: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, s.secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(sansanUpstreamError(raw, status), s.secret)
	}
	return raw, nil
}

func sansanUpstreamError(raw []byte, status int) error {
	message := providers.ProviderExtractErrorMessage(raw)
	codes := sansanErrorCodes(raw)
	if message == "" {
		message = "Sansan request failed with status " + strconv.Itoa(status)
	}
	if len(codes) > 0 {
		message += " (" + strings.Join(codes, ", ") + ")"
	}
	for _, code := range codes {
		if code == "invalid_api_key" {
			return &contract.RuntimeError{Code: "authorization_failed", Status: http.StatusConflict, Message: message}
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}

func sansanErrorCodes(raw []byte) []string {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	items, _ := payload["error"].([]any)
	var codes []string
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if code := providers.ProviderOptionalString(record, "Code"); code != "" {
			codes = append(codes, code)
		} else if code := providers.ProviderOptionalString(record, "code"); code != "" {
			codes = append(codes, code)
		}
	}
	return codes
}

func sansanValidateDetails(value any) error {
	if value == nil {
		return nil
	}
	items, ok := value.([]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "details must be an array.")
	}
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "details entries must be objects.")
		}
		for _, key := range []string{"objectDepartmentId", "accessibleFieldsSettingsName"} {
			if _, err := providers.ProviderInputString(record, key); err != nil {
				return err
			}
		}
	}
	return nil
}

func sansanZeroSeconds(value string) bool {
	timePart := value
	if idx := strings.IndexAny(timePart, "T "); idx >= 0 {
		timePart = timePart[idx+1:]
	}
	parts := strings.Split(timePart, ":")
	if len(parts) < 3 {
		return false
	}
	seconds := parts[2]
	for _, suffix := range []string{"Z", "+", "-"} {
		if idx := strings.Index(seconds, suffix); idx >= 0 {
			seconds = seconds[:idx]
		}
	}
	whole, fraction, _ := strings.Cut(seconds, ".")
	if whole != "00" {
		return false
	}
	for _, digit := range fraction {
		if digit != '0' {
			return false
		}
	}
	return true
}

func sansanStringArray(value any) []string {
	switch typed := value.(type) {
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := providers.ProviderStringOrEmpty(item); text != "" {
				out = append(out, text)
			}
		}
		return out
	case []string:
		return typed
	default:
		return nil
	}
}

func sansanOmit(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(input))
	for k, v := range input {
		skip := false
		for _, key := range keys {
			if k == key {
				skip = true
				break
			}
		}
		if !skip {
			out[k] = v
		}
	}
	return out
}

func (s *sansanSession) storeDownload(data []byte, name, mimeType string) (any, error) {
	if s.executor.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	record, err := s.executor.upload(s.ctx, s.req.Token, name, data, mimeType)
	if err != nil {
		return nil, err
	}
	id := strconv.FormatInt(record.ID, 10)
	return map[string]any{
		"fileId": id, "downloadUrl": "/v1/files/" + id,
		"sizeBytes": record.Size, "name": record.Filename, "mimeType": mimeType,
	}, nil
}

func (s *sansanSession) downloadSource(field string, jpeg bool) ([]byte, error) {
	value, err := providers.ProviderInputString(s.input, field)
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an absolute HTTP or HTTPS URL.", field)
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must target a public host.", field)
	}
	raw, status, err := providers.DoProviderCall(s.ctx, s.executor.client, providers.ProviderCall{Method: http.MethodGet, URL: value})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Cannot download %s.", field)
	}
	if len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is empty.", field)
	}
	if jpeg && (len(raw) < 3 || raw[0] != 0xff || raw[1] != 0xd8 || raw[2] != 0xff) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain a JPEG image.", field)
	}
	return raw, nil
}

func (s *sansanSession) importPath(resource string) string {
	if s.input["ownerUserId"] != nil {
		return "/admin/import/" + resource
	}
	return "/" + resource
}

func (s *sansanSession) uploadBusinessCardImage() (any, error) {
	front, err := s.downloadSource("frontImageUrl", true)
	if err != nil {
		return nil, err
	}
	body := &providers.MultipartBody{}
	body.Parts = append(body.Parts, providers.MultipartPart{
		Name: "frontImage", FileName: "frontImage.jpg", ContentType: "image/jpeg", Content: front,
	})
	if _, ok := s.input["backImageUrl"]; ok {
		back, err := s.downloadSource("backImageUrl", true)
		if err != nil {
			return nil, err
		}
		body.Parts = append(body.Parts, providers.MultipartPart{
			Name: "backImage", FileName: "backImage.jpg", ContentType: "image/jpeg", Content: back,
		})
	}
	for _, key := range []string{"ownerUserId", "exchangeDate", "prioritizeHandWrittenDates", "memo"} {
		if s.input[key] != nil {
			body.Parts = append(body.Parts, providers.MultipartPart{Name: key, Content: []byte(providers.ProviderStringOrEmpty(s.input[key]))})
		}
	}
	for _, value := range sansanStringArray(s.input["languages"]) {
		body.Parts = append(body.Parts, providers.MultipartPart{Name: "language", Content: []byte(value)})
	}
	for _, value := range sansanStringArray(s.input["tagIds"]) {
		body.Parts = append(body.Parts, providers.MultipartPart{Name: "tagIds", Content: []byte(value)})
	}
	raw, err := s.callMultipart(http.MethodPost, s.importPath("bizCards/images"), nil, body)
	if err != nil {
		return nil, err
	}
	return providers.ProviderJSONValue(raw)
}

func (s *sansanSession) getBusinessCardImage() (any, error) {
	id, err := providers.ProviderInputString(s.input, "businessCardId")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" || id == "." || id == ".." {
		return nil, contract.Errorf(contract.ErrInvalidInput, "businessCardId must be a non-empty resource ID.")
	}
	side := providers.ProviderOptionalString(s.input, "side")
	if side == "" {
		side = "front"
	}
	_, data, err := s.callRaw(http.MethodGet, "/bizCards/"+url.PathEscape(id)+"/image", url.Values{"side": {side}}, nil, false)
	if err != nil {
		return nil, err
	}
	return s.storeDownload(data, "sansan-business-card-"+side+".jpg", "image/jpeg")
}

func (s *sansanSession) exportOrganization(resource string) (any, error) {
	query := url.Values{}
	if delimiter := providers.ProviderOptionalString(s.input, "delimiter"); delimiter != "" {
		query.Set("delimiter", delimiter)
	}
	_, data, err := s.callRaw(http.MethodGet, "/organization/"+resource, query, nil, false)
	if err != nil {
		return nil, err
	}
	return s.storeDownload(data, "sansan-"+resource+".csv", "text/csv")
}

func (s *sansanSession) importOrganization(path string, requireImportID bool) (any, error) {
	body := &providers.MultipartBody{}
	separators := map[string]string{"comma": ",", "semicolon": ";", "tab": "\t", "space": " "}
	delimiter := providers.ProviderOptionalString(s.input, "delimiter")
	if delimiter == "" {
		delimiter = "comma"
	}
	separator, ok := separators[delimiter]
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "delimiter must be comma, semicolon, tab, or space.")
	}
	for _, spec := range []struct {
		field, part string
		columns     []string
	}{
		{"users", "user", sansanUserColumns},
		{"departments", "department", sansanDepartmentColumns},
	} {
		urlField := spec.field + "FileUrl"
		if value, exists := s.input[urlField]; exists && value != nil {
			content, err := s.downloadSource(urlField, false)
			if err != nil {
				return nil, err
			}
			body.Parts = append(body.Parts, providers.MultipartPart{
				Name: spec.part, FileName: spec.field + ".csv", ContentType: "text/csv", Content: content,
			})
		} else if rows, ok := s.input[spec.field].([]any); ok && len(rows) > 0 {
			lines := make([]string, 0, len(rows)+1)
			lines = append(lines, strings.Join(spec.columns, separator))
			for _, item := range rows {
				row, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "Sansan import row must be an object.")
				}
				cells := make([]string, len(spec.columns))
				for i, column := range spec.columns {
					cells[i] = sansanCSVCell(row[column], separator)
				}
				lines = append(lines, strings.Join(cells, separator))
			}
			csv := strings.Join(lines, "\r\n") + "\r\n"
			body.Parts = append(body.Parts, providers.MultipartPart{
				Name: spec.part, FileName: spec.field + ".csv", ContentType: "text/csv", Content: []byte(csv),
			})
		}
	}
	query := url.Values{}
	if delimiter := providers.ProviderOptionalString(s.input, "delimiter"); delimiter != "" {
		query.Set("delimiter", delimiter)
	}
	raw, err := s.callMultipart(http.MethodPost, path, query, body)
	if err != nil {
		return nil, err
	}
	if !requireImportID {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{"valid": true, "report": nil}, nil
		}
		report, err := s.storeDownload(raw, "sansan-import-validation.csv", "text/csv")
		if err != nil {
			return nil, err
		}
		return map[string]any{"valid": false, "report": report}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, s.secret)
	}
	record, ok := value.(map[string]any)
	if !ok || providers.ProviderOptionalString(record, "importId") == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sansan import response is missing importId.")
	}
	return record, nil
}

func sansanCSVCell(value any, separator string) string {
	text := providers.ProviderStringOrEmpty(value)
	if strings.ContainsAny(text, separator+"\"\r\n") {
		return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
	}
	return text
}

func (s *sansanSession) getImportStatus() (map[string]any, error) {
	id, err := providers.ProviderInputString(s.input, "importId")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" || id == "." || id == ".." {
		return nil, contract.Errorf(contract.ErrInvalidInput, "importId must be a non-empty resource ID.")
	}
	value, err := s.call(http.MethodGet, "/organization/jobs/"+url.PathEscape(id), nil, nil, false)
	if err != nil {
		return nil, err
	}
	record := value.(map[string]any)
	code, ok := record["importStatus"].(float64)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sansan returned an unknown importStatus.")
	}
	status, ok := sansanImportStates[code]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Sansan returned an unknown importStatus.")
	}
	result := make(map[string]any, len(record)+1)
	for k, v := range record {
		result[k] = v
	}
	result["status"] = status
	return result, nil
}

func (s *sansanSession) getImportResult() (any, error) {
	result, err := s.getImportStatus()
	if err != nil {
		return nil, err
	}
	var report any
	if result["status"] == "completed" || result["status"] == "failed" {
		id, _ := providers.ProviderInputString(s.input, "importId")
		_, data, err := s.callRaw(http.MethodGet, "/organization/jobs/"+url.PathEscape(id)+"/result", nil, nil, false)
		if err != nil {
			return nil, err
		}
		report, err = s.storeDownload(data, "sansan-import-result.csv", "text/csv")
		if err != nil {
			return nil, err
		}
	}
	result["importId"] = providers.ProviderOptionalString(s.input, "importId")
	result["report"] = report
	return result, nil
}
