package devtools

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

const mailtrapBaseURL = "https://mailtrap.io"

type mailtrapExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailtrapExecutor() *mailtrapExecutor {
	return &mailtrapExecutor{client: http.DefaultClient, baseURL: mailtrapBaseURL}
}

type mailtrapCredential struct {
	apiKey    string
	accountID int
}

func mailtrapResolveCredential(credentials string) (mailtrapCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Mailtrap")
	if err != nil {
		return mailtrapCredential{}, err
	}
	var parsed struct {
		AccountID json.Number `json:"accountId"`
	}
	if err := json.Unmarshal([]byte(credentials), &parsed); err != nil {
		return mailtrapCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mailtrap Connection credential must be JSON with an apiKey.")
	}
	credential := mailtrapCredential{apiKey: apiKey}
	if parsed.AccountID != "" {
		accountID, err := strconv.Atoi(parsed.AccountID.String())
		if err != nil || accountID <= 0 {
			return mailtrapCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mailtrap Connection accountId must be a positive integer.")
		}
		credential.accountID = accountID
	}

	return credential, nil
}

type mailtrapAction struct {
	method        string
	pathFor       func(map[string]any, mailtrapCredential) (string, error)
	outputKey     string
	outputArray   bool
	extractData   string
	accept        string
	deleteKey     string
	extraKeys     []string
	body          func(map[string]any) (any, error)
	query         func(map[string]any) url.Values
	notFoundInput bool
}

func mailtrapAccountPath(accountID int, segments ...string) string {
	parts := make([]string, 0, len(segments)+3)
	parts = append(parts, "api", "accounts", strconv.Itoa(accountID))
	for _, segment := range segments {
		parts = append(parts, providers.JSEncode(segment))
	}

	return "/" + strings.Join(parts, "/")
}

func mailtrapPositiveField(input map[string]any, field string) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil || !ok || value <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return strconv.Itoa(value), nil
}

func mailtrapStaticPath(path string) func(map[string]any, mailtrapCredential) (string, error) {
	return func(map[string]any, mailtrapCredential) (string, error) { return path, nil }
}

func mailtrapActionPath(segments ...string) func(map[string]any, mailtrapCredential) (string, error) {
	return func(input map[string]any, credential mailtrapCredential) (string, error) {
		accountID, err := mailtrapAccountID(input, credential)
		if err != nil {
			return "", err
		}

		return mailtrapAccountPath(accountID, segments...), nil
	}
}

func mailtrapAccountID(input map[string]any, credential mailtrapCredential) (int, error) {
	if value := input["accountId"]; value != nil {
		accountID, ok, err := providers.ProviderOptionalInt(input, "accountId")
		if err != nil || !ok || accountID <= 0 {
			return 0, contract.Errorf(contract.ErrInvalidInput, "accountId must be a positive integer.")
		}
		return accountID, nil
	}
	if credential.accountID > 0 {
		return credential.accountID, nil
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "accountId is required when the Mailtrap connection has no default account.")
}

var mailtrapPathLiterals = map[string]bool{
	"clean": true, "all_read": true, "reset_credentials": true, "body.htmlsource": true, "messages": true,
<<<<<<< HEAD
	"projects": true, "inboxes": true, "contacts": true, "lists": true, "fields": true,
	"imports": true, "exports": true, "email_templates": true, "sending_domains": true,
=======
	"contacts": true, "lists": true, "fields": true, "imports": true, "exports": true,
	"email_templates": true, "sending_domains": true, "projects": true, "inboxes": true,
>>>>>>> ticket/202
}

func mailtrapPositiveSegments(fields ...string) func(map[string]any, mailtrapCredential) (string, error) {
	return func(input map[string]any, credential mailtrapCredential) (string, error) {
		accountID, err := mailtrapAccountID(input, credential)
		if err != nil {
			return "", err
		}
		segments := make([]string, 0, len(fields))
		for _, field := range fields {
			if mailtrapPathLiterals[field] {
				segments = append(segments, field)
				continue
			}
			value, err := mailtrapPositiveField(input, field)
			if err != nil {
				return "", err
			}
			segments = append(segments, value)
		}

		return mailtrapAccountPath(accountID, segments...), nil
	}
}

func mailtrapStringSegment(prefix []string, field string) func(map[string]any, mailtrapCredential) (string, error) {
	return func(input map[string]any, credential mailtrapCredential) (string, error) {
		accountID, err := mailtrapAccountID(input, credential)
		if err != nil {
			return "", err
		}
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			return "", err
		}
		segments := append(append([]string{}, prefix...), value)

		return mailtrapAccountPath(accountID, segments...), nil
	}
}

var mailtrapSpecs = map[string]mailtrapAction{
	"mailtrap.list_accounts": {
		method: http.MethodGet, outputKey: "accounts", outputArray: true,
		pathFor: mailtrapStaticPath("/api/accounts"),
	},
	"mailtrap.list_projects": {
		method: http.MethodGet, outputKey: "projects", outputArray: true,
		pathFor: mailtrapActionPath("projects"),
	},
	"mailtrap.get_project": {
		method: http.MethodGet, outputKey: "project", pathFor: mailtrapPositiveSegments("projects", "projectId"), notFoundInput: true,
	},
	"mailtrap.update_project": {
		method: http.MethodPatch, outputKey: "project", pathFor: mailtrapPositiveSegments("projects", "projectId"), notFoundInput: true,
		body: func(input map[string]any) (any, error) {
			project, ok := input["project"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "project must be an object.")
			}
			name, err := providers.ProviderInputString(project, "name")
			if err != nil {
				return nil, err
			}
			return map[string]any{"project": map[string]any{"name": name}}, nil
		},
	},
	"mailtrap.delete_project": {
		method: http.MethodDelete, pathFor: mailtrapPositiveSegments("projects", "projectId"), deleteKey: "projectId", notFoundInput: true,
	},
	"mailtrap.list_inboxes": {
		method: http.MethodGet, outputKey: "inboxes", outputArray: true, pathFor: mailtrapActionPath("inboxes"),
	},
	"mailtrap.get_inbox": {
		method: http.MethodGet, outputKey: "inbox", pathFor: mailtrapPositiveSegments("inboxes", "inboxId"), notFoundInput: true,
	},
	"mailtrap.update_inbox": {
		method: http.MethodPatch, outputKey: "inbox", pathFor: mailtrapPositiveSegments("inboxes", "inboxId"), notFoundInput: true,
		body: func(input map[string]any) (any, error) {
			inbox, ok := input["inbox"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "inbox must be an object.")
			}
			return map[string]any{"inbox": providers.ProviderCompactMap(map[string]any{
				"name": inbox["name"], "email_username": inbox["emailUsername"],
			})}, nil
		},
	},
	"mailtrap.clean_inbox": {
		method: http.MethodPatch, outputKey: "inbox", pathFor: mailtrapPositiveSegments("inboxes", "inboxId", "clean"), notFoundInput: true,
	},
	"mailtrap.mark_inbox_as_read": {
		method: http.MethodPatch, outputKey: "inbox", pathFor: mailtrapPositiveSegments("inboxes", "inboxId", "all_read"), notFoundInput: true,
	},
	"mailtrap.reset_inbox_credentials": {
		method: http.MethodPatch, outputKey: "inbox", pathFor: mailtrapPositiveSegments("inboxes", "inboxId", "reset_credentials"), notFoundInput: true,
	},
	"mailtrap.list_messages": {
		method: http.MethodGet, outputKey: "messages", outputArray: true, extraKeys: []string{"inboxId"},
		pathFor: mailtrapPositiveSegments("inboxes", "inboxId", "messages"),
		query:   mailtrapMessageQuery,
	},
	"mailtrap.get_message": {
		method: http.MethodGet, outputKey: "message", extraKeys: []string{"inboxId"},
		pathFor: mailtrapPositiveSegments("inboxes", "inboxId", "messages", "messageId"), notFoundInput: true,
	},
	"mailtrap.get_message_html_source": {
		method: http.MethodGet, outputKey: "htmlSource", accept: "text/html",
		extraKeys: []string{"inboxId", "messageId"},
		pathFor:   mailtrapPositiveSegments("inboxes", "inboxId", "messages", "messageId", "body.htmlsource"), notFoundInput: true,
	},
	"mailtrap.create_contact": {
		method: http.MethodPost, outputKey: "contact", extractData: "data",
		pathFor: mailtrapActionPath("contacts"),
		body: func(input map[string]any) (any, error) {
			contact, ok := input["contact"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contact must be an object.")
			}
			email, err := providers.ProviderInputString(contact, "email")
			if err != nil {
				return nil, err
			}
			return map[string]any{"contact": providers.ProviderCompactMap(map[string]any{
				"email": email, "fields": contact["fields"], "list_ids": mailtrapPositiveIntArray(contact["listIds"]),
			})}, nil
		},
	},
	"mailtrap.get_contact": {
		method: http.MethodGet, outputKey: "contact", extractData: "data", notFoundInput: true,
		pathFor: mailtrapStringSegment([]string{"contacts"}, "contactIdentifier"),
	},
	"mailtrap.update_contact": {
		method: http.MethodPatch, notFoundInput: true,
		pathFor: mailtrapStringSegment([]string{"contacts"}, "contactIdentifier"),
		body: func(input map[string]any) (any, error) {
			contact, ok := input["contact"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contact must be an object.")
			}
			body := providers.ProviderCompactMap(map[string]any{
				"email": contact["email"], "fields": contact["fields"],
				"list_ids_included": mailtrapPositiveIntArray(contact["listIdsIncluded"]),
				"list_ids_excluded": mailtrapPositiveIntArray(contact["listIdsExcluded"]),
				"unsubscribed":      contact["unsubscribed"],
			})
			return map[string]any{"contact": body}, nil
		},
	},
	"mailtrap.delete_contact": {
		method: http.MethodDelete, deleteKey: "contactIdentifier", notFoundInput: true,
		pathFor: mailtrapStringSegment([]string{"contacts"}, "contactIdentifier"),
	},
	"mailtrap.list_contact_lists": {
		method: http.MethodGet, outputKey: "contactLists", outputArray: true,
		pathFor: mailtrapActionPath("contacts", "lists"),
	},
	"mailtrap.get_contact_list": {
		method: http.MethodGet, outputKey: "contactList", pathFor: mailtrapPositiveSegments("contacts", "lists", "listId"), notFoundInput: true,
	},
	"mailtrap.create_contact_list": {
		method: http.MethodPost, outputKey: "contactList", pathFor: mailtrapActionPath("contacts", "lists"),
		body: mailtrapNameBody,
	},
	"mailtrap.update_contact_list": {
		method: http.MethodPatch, outputKey: "contactList",
		pathFor: mailtrapPositiveSegments("contacts", "lists", "listId"), body: mailtrapNameBody, notFoundInput: true,
	},
	"mailtrap.delete_contact_list": {
		method: http.MethodDelete, deleteKey: "listId",
		pathFor: mailtrapPositiveSegments("contacts", "lists", "listId"), notFoundInput: true,
	},
	"mailtrap.list_contact_fields": {
		method: http.MethodGet, outputKey: "contactFields", outputArray: true,
		pathFor: mailtrapActionPath("contacts", "fields"),
	},
	"mailtrap.get_contact_field": {
		method: http.MethodGet, outputKey: "contactField",
		pathFor: mailtrapPositiveSegments("contacts", "fields", "fieldId"), notFoundInput: true,
	},
	"mailtrap.create_contact_field": {
		method: http.MethodPost, outputKey: "contactField", pathFor: mailtrapActionPath("contacts", "fields"),
		body: func(input map[string]any) (any, error) {
			name, err := providers.ProviderInputString(input, "name")
			if err != nil {
				return nil, err
			}
			dataType, err := providers.ProviderInputString(input, "dataType")
			if err != nil {
				return nil, err
			}
			mergeTag, err := providers.ProviderInputString(input, "mergeTag")
			if err != nil {
				return nil, err
			}
			return map[string]any{"name": name, "data_type": dataType, "merge_tag": mergeTag}, nil
		},
	},
	"mailtrap.update_contact_field": {
		method: http.MethodPatch, outputKey: "contactField",
		pathFor: mailtrapPositiveSegments("contacts", "fields", "fieldId"), notFoundInput: true,
		body: func(input map[string]any) (any, error) {
			return providers.ProviderCompactMap(map[string]any{
				"name": input["name"], "merge_tag": input["mergeTag"],
			}), nil
		},
	},
	"mailtrap.delete_contact_field": {
		method: http.MethodDelete, deleteKey: "fieldId",
		pathFor: mailtrapPositiveSegments("contacts", "fields", "fieldId"), notFoundInput: true,
	},
	"mailtrap.import_contacts": {
		method: http.MethodPost, outputKey: "contactImport", pathFor: mailtrapActionPath("contacts", "imports"),
		body: func(input map[string]any) (any, error) {
			items, ok := input["contacts"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contacts must be an array.")
			}
			contacts := make([]any, 0, len(items))
			for i, item := range items {
				record, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "contacts[%d] must be an object.", i)
				}
				email, err := providers.ProviderInputString(record, "email")
				if err != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "contacts[%d].email must be a non-empty string.", i)
				}
				contacts = append(contacts, providers.ProviderCompactMap(map[string]any{
					"email": email, "fields": record["fields"],
					"list_ids_included": mailtrapPositiveIntArray(record["listIdsIncluded"]),
					"list_ids_excluded": mailtrapPositiveIntArray(record["listIdsExcluded"]),
				}))
			}
			return map[string]any{"contacts": contacts}, nil
		},
	},
	"mailtrap.get_contact_import": {
		method: http.MethodGet, outputKey: "contactImport",
		pathFor: mailtrapPositiveSegments("contacts", "imports", "importId"), notFoundInput: true,
	},
	"mailtrap.create_contact_export": {
		method: http.MethodPost, outputKey: "contactExport", pathFor: mailtrapActionPath("contacts", "exports"),
		body: func(input map[string]any) (any, error) {
			body := map[string]any{}
			if filters, exists := input["filters"]; exists && filters != nil {
				if _, ok := filters.([]any); !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be an array.")
				}
				body["filters"] = filters
			}
			return body, nil
		},
	},
	"mailtrap.get_contact_export": {
		method: http.MethodGet, outputKey: "contactExport",
		pathFor: mailtrapPositiveSegments("contacts", "exports", "exportId"), notFoundInput: true,
	},
	"mailtrap.create_contact_event": {
		method: http.MethodPost, outputKey: "contactEvent", extraKeys: []string{"contactIdentifier"}, notFoundInput: true,
		pathFor: mailtrapStringSegment([]string{"contacts"}, "contactIdentifier"),
		body: func(input map[string]any) (any, error) {
			name, err := providers.ProviderInputString(input, "name")
			if err != nil {
				return nil, err
			}
			return providers.ProviderCompactMap(map[string]any{"name": name, "params": input["params"]}), nil
		},
	},
	"mailtrap.list_email_templates": {
		method: http.MethodGet, outputKey: "emailTemplates", outputArray: true,
		pathFor: mailtrapActionPath("email_templates"),
	},
	"mailtrap.get_email_template": {
		method: http.MethodGet, outputKey: "emailTemplate",
		pathFor: mailtrapPositiveSegments("email_templates", "emailTemplateId"), notFoundInput: true,
	},
	"mailtrap.create_email_template": {
		method: http.MethodPost, outputKey: "emailTemplate", pathFor: mailtrapActionPath("email_templates"),
		body: mailtrapEmailTemplateBody,
	},
	"mailtrap.update_email_template": {
		method: http.MethodPatch, outputKey: "emailTemplate",
		pathFor: mailtrapPositiveSegments("email_templates", "emailTemplateId"), body: mailtrapEmailTemplateBody, notFoundInput: true,
	},
	"mailtrap.delete_email_template": {
		method: http.MethodDelete, deleteKey: "emailTemplateId",
		pathFor: mailtrapPositiveSegments("email_templates", "emailTemplateId"), notFoundInput: true,
	},
	"mailtrap.list_sending_domains": {
		method: http.MethodGet, outputKey: "sendingDomains", outputArray: true, extractData: "data",
		pathFor: mailtrapActionPath("sending_domains"),
	},
	"mailtrap.get_sending_domain": {
		method: http.MethodGet, outputKey: "sendingDomain",
		pathFor: mailtrapPositiveSegments("sending_domains", "sendingDomainId"), notFoundInput: true,
	},
	"mailtrap.create_sending_domain": {
		method: http.MethodPost, outputKey: "sendingDomain", pathFor: mailtrapActionPath("sending_domains"),
		body: func(input map[string]any) (any, error) {
			domain, ok := input["sendingDomain"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sendingDomain must be an object.")
			}
			name, err := providers.ProviderInputString(domain, "domainName")
			if err != nil {
				return nil, err
			}
			return map[string]any{"sending_domain": map[string]any{"domain_name": name}}, nil
		},
	},
	"mailtrap.delete_sending_domain": {
		method: http.MethodDelete, deleteKey: "sendingDomainId",
		pathFor: mailtrapPositiveSegments("sending_domains", "sendingDomainId"), notFoundInput: true,
	},
	"mailtrap.list_suppressions": {
		method: http.MethodGet, outputKey: "suppressions", outputArray: true,
		pathFor: mailtrapActionPath("suppressions"),
		query: func(input map[string]any) url.Values {
			query := url.Values{}
			for inputKey, queryKey := range map[string]string{"email": "email", "startTime": "start_time", "endTime": "end_time"} {
				if value := input[inputKey]; value != nil {
					query.Set(queryKey, providers.ProviderQueryString(value))
				}
			}
			return query
		},
	},
	"mailtrap.get_sending_stats": {
		method: http.MethodGet, outputKey: "stats", pathFor: mailtrapActionPath("stats"),
		query: mailtrapStatsQuery,
	},
	"mailtrap.get_sending_stats_by_date": {
		method: http.MethodGet, outputKey: "statsByDate", outputArray: true,
		pathFor: mailtrapActionPath("stats", "date"), query: mailtrapStatsQuery,
	},
	"mailtrap.get_sending_stats_by_domains": {
		method: http.MethodGet, outputKey: "statsByDomains", outputArray: true,
		pathFor: mailtrapActionPath("stats", "domains"), query: mailtrapStatsQuery,
	},
	"mailtrap.get_sending_stats_by_categories": {
		method: http.MethodGet, outputKey: "statsByCategories", outputArray: true,
		pathFor: mailtrapActionPath("stats", "categories"), query: mailtrapStatsQuery,
	},
	"mailtrap.get_sending_stats_by_esp": {
		method: http.MethodGet, outputKey: "statsByEmailServiceProviders", outputArray: true,
		pathFor: mailtrapActionPath("stats", "email_service_providers"), query: mailtrapStatsQuery,
	},
	"mailtrap.get_permission_resources": {
		method: http.MethodGet, outputKey: "resources", outputArray: true,
		pathFor: mailtrapActionPath("permissions", "resources"),
	},
	"mailtrap.get_billing_usage": {
		method: http.MethodGet, outputKey: "billingUsage", pathFor: mailtrapActionPath("billing", "usage"),
	},
}

func (e *mailtrapExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := mailtrapSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := mailtrapResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	path, err := spec.pathFor(req.Input, credential)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(req.ActionID, "mailtrap.get_sending_stats") {
		for _, field := range []string{"startDate", "endDate"} {
			if _, err := providers.ProviderInputString(req.Input, field); err != nil {
				return nil, err
			}
		}
	}
	call := providers.ProviderCall{
		Method:  spec.method,
		URL:     e.baseURL + path,
		Headers: map[string]string{"Authorization": "Bearer " + credential.apiKey, "Accept": "application/json"},
	}
	if spec.query != nil {
		query := spec.query(req.Input)
		if len(query) > 0 {
			call.URL += "?" + query.Encode()
		}
	}
	if spec.body != nil {
		body, err := spec.body(req.Input)
		if err != nil {
			return nil, err
		}
		call.Body = body
	}
	if spec.accept != "" {
		call.Headers["Accept"] = spec.accept
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailtrap", credential.apiKey, spec.notFoundInput)
	if err != nil {
		return nil, err
	}
	output := map[string]any{}
	if spec.pathFor != nil && req.ActionID != "mailtrap.list_accounts" {
		accountID, err := mailtrapAccountID(req.Input, credential)
		if err == nil {
			output["accountId"] = accountID
		}
	}
	for _, key := range spec.extraKeys {
		if value, ok := req.Input[key]; ok {
			output[key] = value
		}
	}
	if spec.deleteKey != "" {
		if value, ok := req.Input[spec.deleteKey]; ok {
			output[spec.deleteKey] = value
		}
		output["deleted"] = true
		return output, nil
	}
	if spec.accept == "text/html" {
		output[spec.outputKey] = strings.TrimSpace(string(raw))
		return output, nil
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.apiKey)
	}
	if spec.extractData != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mailtrap response is not an object.")
		}
		payload, ok = record[spec.extractData]
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mailtrap response is missing %s.", spec.extractData)
		}
	}
	if spec.outputArray {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mailtrap response is not an array.")
		}
		output[spec.outputKey] = items
		return output, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mailtrap response is not an object.")
	}
	if req.ActionID == "mailtrap.update_contact" {
		action, _ := record["action"].(string)
		data, ok := record["data"].(map[string]any)
		if action == "" || !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mailtrap contact update response is missing action or data.")
		}
		output["action"] = action
		output["contact"] = data
		return output, nil
	}
	output[spec.outputKey] = record

	return output, nil
}

func mailtrapNameBody(input map[string]any) (any, error) {
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return nil, err
	}

	return map[string]any{"name": name}, nil
}

func mailtrapEmailTemplateBody(input map[string]any) (any, error) {
	template, ok := input["emailTemplate"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "emailTemplate must be an object.")
	}

	return map[string]any{"email_template": providers.ProviderCompactMap(map[string]any{
		"name": template["name"], "subject": template["subject"], "category": template["category"],
		"body_html": template["bodyHtml"], "body_text": template["bodyText"],
	})}, nil
}

func mailtrapMessageQuery(input map[string]any) url.Values {
	query := url.Values{}
	if value := input["search"]; value != nil {
		query.Set("search", providers.ProviderQueryString(value))
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "lastId"); err == nil && ok {
		query.Set("last_id", providers.ProviderQueryString(value))
	} else if value, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok {
		query.Set("page", providers.ProviderQueryString(value))
	}

	return query
}

func mailtrapStatsQuery(input map[string]any) url.Values {
	query := url.Values{}
	for _, field := range []string{"startDate", "endDate"} {
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			continue
		}
		queryKey := "start_date"
		if field == "endDate" {
			queryKey = "end_date"
		}
		query.Set(queryKey, value)
	}
	for inputKey, queryKey := range map[string]string{
		"sendingDomainIds": "sending_domain_ids[]", "sendingStreams": "sending_streams[]",
		"categories": "categories[]", "emailServiceProviders": "email_service_providers[]",
	} {
		items, ok := input[inputKey].([]any)
		if !ok {
			continue
		}
		for _, item := range items {
			query.Add(queryKey, providers.ProviderQueryString(item))
		}
	}

	return query
}

func mailtrapPositiveIntArray(value any) []int {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]int, 0, len(items))
	for _, item := range items {
		switch typed := item.(type) {
		case int:
			if typed > 0 {
				result = append(result, typed)
			}
		case float64:
			if typed > 0 && typed == float64(int(typed)) {
				result = append(result, int(typed))
			}
		}
	}
	if len(result) == 0 {
		return nil
	}

	return result
}
