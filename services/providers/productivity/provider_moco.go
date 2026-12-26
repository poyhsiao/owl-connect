package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mocoDefaultAPIBaseURL = "https://moco.mocoapp.com/api/v1"

var mocoAccountPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type mocoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMocoExecutor() *mocoExecutor {
	return &mocoExecutor{client: http.DefaultClient, baseURL: mocoDefaultAPIBaseURL}
}

func (e *mocoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MOCO", providers.APIKeyHeader("Authorization", "Token token="))
	if err != nil {
		return nil, err
	}

	baseURL := e.baseURL
	if baseURL == "" || baseURL == mocoDefaultAPIBaseURL {
		account, err := mocoAccount(req.Credentials)
		if err != nil {
			return nil, err
		}
		baseURL = "https://" + account + ".mocoapp.com/api/v1"
	}

	path, query, field, err := mocoBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	requestURL := baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}

	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            requestURL,
		Headers:        map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json"},
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, mocoErrorMessage(payload)), secret)
	}

	result := map[string]any{field: payload}
	if field == "companies" || field == "contacts" {
		result["pagination"] = mocoPagination(responseHeader)
	}
	return result, nil
}

func mocoAccount(credentials string) (string, error) {
	var fields map[string]any
	if err := json.Unmarshal([]byte(credentials), &fields); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "MOCO credential must be a JSON object.")
	}
	value, _ := fields["account"].(string)
	account := mocoNormalizeAccount(value)
	if account == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "MOCO account is required.")
	}
	return account, nil
}

func mocoNormalizeAccount(raw string) string {
	value := strings.TrimSpace(raw)
	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme != "https" || !strings.HasSuffix(parsed.Hostname(), ".mocoapp.com") {
			return ""
		}
		value = strings.TrimSuffix(parsed.Hostname(), ".mocoapp.com")
	} else {
		value = strings.TrimSuffix(value, ".mocoapp.com")
	}
	value = strings.Trim(value, "/")
	if !mocoAccountPattern.MatchString(value) {
		return ""
	}
	return value
}

func mocoBuildRequest(action string, input map[string]any) (string, url.Values, string, error) {
	query := url.Values{}
	addPagination := func() error {
		if n, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return err
		} else if ok {
			query.Set("page", strconv.Itoa(n))
		}
		if n, ok, err := providers.ProviderOptionalInt(input, "perPage"); err != nil {
			return err
		} else if ok {
			query.Set("per_page", strconv.Itoa(n))
		}
		if updated := providers.ProviderOptionalString(input, "updatedAfter"); updated != "" {
			query.Set("updated_after", updated)
		}
		sortBy := providers.ProviderOptionalString(input, "sortBy")
		if sortBy != "" {
			if direction := providers.ProviderOptionalString(input, "sortDirection"); direction != "" {
				sortBy += " " + direction
			}
			query.Set("sort_by", sortBy)
		}
		return nil
	}
	addTags := func() {
		if tags, ok := input["tags"].([]any); ok {
			values := make([]string, 0, len(tags))
			for _, tag := range tags {
				if text := providers.ProviderStringValue(tag); text != "" {
					values = append(values, text)
				}
			}
			if len(values) > 0 {
				query.Set("tags", strings.Join(values, ","))
			}
		}
	}

	switch action {
	case "moco.get_profile":
		return "/profile", query, "profile", nil
	case "moco.list_companies":
		if err := addPagination(); err != nil {
			return "", nil, "", err
		}
		addTags()
		if archived, ok := input["includeArchived"].(bool); ok {
			query.Set("include_archived", strconv.FormatBool(archived))
		}
		for _, name := range []string{"type", "identifier", "term"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				query.Set(name, value)
			}
		}
		return "/companies", query, "companies", nil
	case "moco.get_company":
		id, err := mocoPositiveID(input, "companyId")
		if err != nil {
			return "", nil, "", err
		}
		return "/companies/" + providers.JSEncode(id), query, "company", nil
	case "moco.list_contacts":
		if err := addPagination(); err != nil {
			return "", nil, "", err
		}
		addTags()
		for _, name := range []string{"term", "phone"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				query.Set(name, value)
			}
		}
		return "/contacts/people", query, "contacts", nil
	case "moco.get_contact":
		id, err := mocoPositiveID(input, "contactId")
		if err != nil {
			return "", nil, "", err
		}
		return "/contacts/people/" + providers.JSEncode(id), query, "contact", nil
	default:
		return "", nil, "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func mocoPositiveID(input map[string]any, field string) (string, error) {
	value, exists := input[field]
	if !exists || value == nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	text := providers.ProviderStringValue(value)
	n, err := strconv.Atoi(text)
	if err != nil || n <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}
	return strconv.Itoa(n), nil
}

func mocoPagination(header http.Header) map[string]any {
	page, _ := strconv.Atoi(header.Get("X-Page"))
	perPage, _ := strconv.Atoi(header.Get("X-Per-Page"))
	total, _ := strconv.Atoi(header.Get("X-Total"))
	return map[string]any{
		"page":        page,
		"perPage":     perPage,
		"total":       total,
		"hasNextPage": mocoNextPage(header.Get("Link")) > 0,
		"nextPage":    mocoNextPage(header.Get("Link")),
	}
}

func mocoNextPage(link string) int {
	for _, part := range strings.Split(link, ",") {
		if !strings.Contains(part, `rel="next"`) {
			continue
		}
		start := strings.Index(part, "<")
		end := strings.Index(part, ">")
		if start < 0 || end <= start {
			continue
		}
		parsed, err := url.Parse(part[start+1 : end])
		if err != nil {
			continue
		}
		page, err := strconv.Atoi(parsed.Query().Get("page"))
		if err == nil {
			return page
		}
	}
	return 0
}

func mocoErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message := providers.ProviderOptionalString(record, key); message != "" {
			return message
		}
	}
	return ""
}
