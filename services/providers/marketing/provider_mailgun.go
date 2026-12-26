package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mailgunBaseURL = "https://api.mailgun.net"

var mailgunSuppressionPaths = map[string]string{
	"bounce": "bounces", "complaint": "complaints", "unsubscribe": "unsubscribes", "allowlist": "whitelists",
}

type mailgunExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailgunExecutor() *mailgunExecutor {
	return &mailgunExecutor{client: http.DefaultClient, baseURL: mailgunBaseURL}
}

type mailgunCredential struct {
	apiKey        string
	baseURL       string
	authorization string
}

func (e *mailgunExecutor) resolveCredential(credentials string) (mailgunCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Mailgun")
	if err != nil {
		return mailgunCredential{}, err
	}
	var parsed struct {
		APIBaseURL string `json:"apiBaseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &parsed); err != nil {
		return mailgunCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mailgun Connection credential must be JSON with an apiKey.")
	}
	baseURL := mailgunBaseURL
	if raw := strings.TrimSpace(parsed.APIBaseURL); raw != "" {
		if raw != mailgunBaseURL && raw != "https://api.eu.mailgun.net" {
			return mailgunCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mailgun Connection apiBaseUrl must be an official Mailgun API URL.")
		}
		baseURL = raw
	}
	if e.baseURL != mailgunBaseURL {
		baseURL = e.baseURL
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte("api:"+apiKey))

	return mailgunCredential{apiKey: apiKey, baseURL: baseURL, authorization: authorization}, nil
}

func (c mailgunCredential) redactError(err error) error {
	for _, secret := range []string{c.authorization, "api:" + c.apiKey, c.apiKey} {
		err = providers.ProviderRedactError(err, secret)
	}

	return err
}

func (e *mailgunExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": credential.authorization},
		Method:  http.MethodGet,
	}
	switch req.ActionID {
	case "mailgun.list_domains":
		call.URL = credential.baseURL + "/v4/domains"
		call.URL += mailgunQuery(req.Input, map[string]string{
			"limit": "limit", "skip": "skip", "state": "state", "sort": "sort",
			"authority": "authority", "search": "search", "includeSubaccounts": "include_subaccounts",
		})
	case "mailgun.get_domain", "mailgun.verify_domain", "mailgun.get_domain_tracking_settings":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "mailgun.get_domain":
			call.URL = credential.baseURL + "/v4/domains/" + providers.JSEncode(domain)
		case "mailgun.verify_domain":
			call.Method, call.URL = http.MethodPut, credential.baseURL+"/v4/domains/"+providers.JSEncode(domain)+"/verify"
		case "mailgun.get_domain_tracking_settings":
			call.URL = credential.baseURL + "/v3/domains/" + providers.JSEncode(domain) + "/tracking"
		}
	case "mailgun.update_domain_tracking_settings":
		return e.updateTrackingSettings(ctx, credential, req.Input)
	case "mailgun.send_email":
		return e.sendEmail(ctx, credential, req.Input)
	case "mailgun.list_events":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		call.URL = credential.baseURL + "/v3/" + providers.JSEncode(domain) + "/events" +
			mailgunQuery(req.Input, map[string]string{
				"begin": "begin", "end": "end", "ascending": "ascending", "limit": "limit",
				"event": "event", "severity": "severity", "recipient": "recipient", "from": "from",
				"to": "to", "subject": "subject", "messageId": "message-id", "tags": "tags",
			})
	case "mailgun.add_suppression":
		return e.addSuppression(ctx, credential, req.Input)
	case "mailgun.list_suppressions", "mailgun.get_suppression", "mailgun.delete_suppression":
		domain, kind, err := mailgunDomainKind(req.Input)
		if err != nil {
			return nil, err
		}
		path := credential.baseURL + "/v3/" + providers.JSEncode(domain) + "/" + kind
		switch req.ActionID {
		case "mailgun.list_suppressions":
			call.URL = path + mailgunQuery(req.Input, map[string]string{
				"limit": "limit", "page": "page", "address": "address", "term": "term",
			})
		default:
			value, err := providers.ProviderInputString(req.Input, "value")
			if err != nil {
				return nil, err
			}
			call.URL = path + "/" + providers.JSEncode(value)
			if req.ActionID == "mailgun.delete_suppression" {
				call.Method = http.MethodDelete
			}
		}
	case "mailgun.list_templates":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		call.URL = credential.baseURL + "/v3/" + providers.JSEncode(domain) + "/templates" +
			mailgunQuery(req.Input, map[string]string{"page": "page", "limit": "limit", "pivot": "p"})
	case "mailgun.get_template":
		domain, templateName, err := mailgunDomainTemplate(req.Input)
		if err != nil {
			return nil, err
		}
		query := ""
		if active, ok, err := providers.ProviderOptionalBool(req.Input, "active"); err != nil {
			return nil, err
		} else if ok && active {
			query = "?active=yes"
		}
		call.URL = credential.baseURL + "/v3/" + providers.JSEncode(domain) + "/templates/" + providers.JSEncode(templateName) + query
	case "mailgun.create_template":
		return e.createTemplate(ctx, credential, req.Input)
	case "mailgun.list_template_versions":
		domain, templateName, err := mailgunDomainTemplate(req.Input)
		if err != nil {
			return nil, err
		}
		call.URL = credential.baseURL + "/v3/" + providers.JSEncode(domain) + "/templates/" + providers.JSEncode(templateName) + "/versions" +
			mailgunQuery(req.Input, map[string]string{"page": "page", "limit": "limit", "pivot": "p"})
	case "mailgun.get_template_version":
		domain, templateName, err := mailgunDomainTemplate(req.Input)
		if err != nil {
			return nil, err
		}
		versionName, err := providers.ProviderInputString(req.Input, "versionName")
		if err != nil {
			return nil, err
		}
		call.URL = credential.baseURL + "/v3/" + providers.JSEncode(domain) + "/templates/" +
			providers.JSEncode(templateName) + "/versions/" + providers.JSEncode(versionName)
	case "mailgun.create_template_version":
		return e.createTemplateVersion(ctx, credential, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailgun", credential.apiKey, false)
	if err != nil {
		return nil, credential.redactError(err)
	}

	return providers.ProviderJSONValue(raw)
}

func (e *mailgunExecutor) requestForm(ctx context.Context, credential mailgunCredential, method, path string, form url.Values) (any, error) {
	call := providers.ProviderCall{
		Method:  method,
		URL:     credential.baseURL + path,
		Form:    form,
		Headers: map[string]string{"Authorization": credential.authorization},
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailgun", credential.apiKey, false)
	if err != nil {
		return nil, credential.redactError(err)
	}

	return providers.ProviderJSONValue(raw)
}

func (e *mailgunExecutor) sendEmail(ctx context.Context, credential mailgunCredential, input map[string]any) (any, error) {
	domain, err := providers.ProviderInputString(input, "domain")
	if err != nil {
		return nil, err
	}
	if mailgunOptionalString(input, "text") == "" && mailgunOptionalString(input, "html") == "" &&
		mailgunOptionalString(input, "ampHtml") == "" && mailgunOptionalString(input, "template") == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of text, html, ampHtml, or template is required.")
	}
	if mailgunOptionalString(input, "template") == "" {
		if _, err := providers.ProviderInputString(input, "from"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(input, "subject"); err != nil {
			return nil, err
		}
	}

	form := url.Values{}
	mailgunSetString(form, "from", input["from"])
	mailgunSetStringArray(form, "to", input["to"])
	mailgunSetStringArray(form, "cc", input["cc"])
	mailgunSetStringArray(form, "bcc", input["bcc"])
	mailgunSetString(form, "subject", input["subject"])
	mailgunSetString(form, "text", input["text"])
	mailgunSetString(form, "html", input["html"])
	mailgunSetString(form, "amp-html", input["ampHtml"])
	mailgunSetString(form, "template", input["template"])
	mailgunSetString(form, "t:version", input["templateVersion"])
	mailgunSetBoolYes(form, "t:text", input["templateText"])
	mailgunSetJSON(form, "t:variables", input["templateVariables"])
	mailgunSetJSON(form, "recipient-variables", input["recipientVariables"])
	mailgunSetStringArray(form, "o:tag", input["tags"])
	for inputKey, formKey := range map[string]string{
		"deliveryTime": "o:deliverytime", "deliverWithin": "o:deliver-within", "dkim": "o:dkim",
		"tracking": "o:tracking", "trackingClicks": "o:tracking-clicks", "trackingOpens": "o:tracking-opens",
		"sendingIp": "o:sending-ip", "sendingIpPool": "o:sending-ip-pool",
	} {
		mailgunSetString(form, formKey, input[inputKey])
	}
	mailgunSetBoolYes(form, "o:testmode", input["testMode"])
	mailgunSetBoolYesNo(form, "o:require-tls", input["requireTls"])
	mailgunSetBoolYesNo(form, "o:skip-verification", input["skipVerification"])
	mailgunSetPrefixedRecord(form, "h:", input["headers"])
	mailgunSetPrefixedRecord(form, "v:", input["variables"])

	return e.requestForm(ctx, credential, http.MethodPost, "/v3/"+providers.JSEncode(domain)+"/messages", form)
}

func (e *mailgunExecutor) addSuppression(ctx context.Context, credential mailgunCredential, input map[string]any) (any, error) {
	domain, kind, err := mailgunDomainKind(input)
	if err != nil {
		return nil, err
	}
	if kind == "allowlist" {
		if mailgunOptionalString(input, "address") == "" && mailgunOptionalString(input, "allowlistDomain") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "address or allowlistDomain is required for allowlist records.")
		}
	} else if _, err := providers.ProviderInputString(input, "address"); err != nil {
		return nil, err
	}
	form := url.Values{}
	mailgunSetString(form, "address", input["address"])
	if kind == "allowlist" {
		mailgunSetString(form, "domain", input["allowlistDomain"])
	} else {
		mailgunSetString(form, "created_at", input["createdAt"])
	}
	if kind == "bounce" {
		mailgunSetString(form, "code", input["code"])
		mailgunSetString(form, "error", input["error"])
	}
	if kind == "unsubscribe" {
		mailgunSetString(form, "tags", input["tags"])
	}

	return e.requestForm(ctx, credential, http.MethodPost, "/v3/"+providers.JSEncode(domain)+"/"+kind, form)
}

func (e *mailgunExecutor) createTemplate(ctx context.Context, credential mailgunCredential, input map[string]any) (any, error) {
	domain, err := providers.ProviderInputString(input, "domain")
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	for inputKey, formKey := range map[string]string{
		"name": "name", "description": "description", "createdBy": "createdBy",
		"template": "template", "tag": "tag", "comment": "comment",
	} {
		mailgunSetString(form, formKey, input[inputKey])
	}
	mailgunSetJSON(form, "headers", input["headers"])

	return e.requestForm(ctx, credential, http.MethodPost, "/v3/"+providers.JSEncode(domain)+"/templates", form)
}

func (e *mailgunExecutor) createTemplateVersion(ctx context.Context, credential mailgunCredential, input map[string]any) (any, error) {
	domain, templateName, err := mailgunDomainTemplate(input)
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	for inputKey, formKey := range map[string]string{
		"template": "template", "tag": "tag", "comment": "comment",
	} {
		mailgunSetString(form, formKey, input[inputKey])
	}
	mailgunSetBoolYes(form, "active", input["active"])
	mailgunSetJSON(form, "headers", input["headers"])

	return e.requestForm(ctx, credential, http.MethodPost,
		"/v3/"+providers.JSEncode(domain)+"/templates/"+providers.JSEncode(templateName)+"/versions", form)
}

func (e *mailgunExecutor) updateTrackingSettings(ctx context.Context, credential mailgunCredential, input map[string]any) (any, error) {
	domain, err := providers.ProviderInputString(input, "domain")
	if err != nil {
		return nil, err
	}
	output := map[string]any{}
	if open, ok := input["open"].(map[string]any); ok {
		if _, hasActive := open["active"]; hasActive {
			form := url.Values{}
			mailgunSetBoolTrueFalse(form, "active", open["active"])
			mailgunSetBoolTrueFalse(form, "place_at_the_top", open["placeAtTheTop"])
			result, err := e.requestForm(ctx, credential, http.MethodPut,
				"/v3/domains/"+providers.JSEncode(domain)+"/tracking/open", form)
			if err != nil {
				return nil, err
			}
			output["open"] = result
		}
	}
	if click, ok := input["click"].(map[string]any); ok {
		if _, hasActive := click["active"]; hasActive {
			form := url.Values{}
			mailgunSetString(form, "active", click["active"])
			result, err := e.requestForm(ctx, credential, http.MethodPut,
				"/v3/domains/"+providers.JSEncode(domain)+"/tracking/click", form)
			if err != nil {
				return nil, err
			}
			output["click"] = result
		}
	}
	if unsubscribe, ok := input["unsubscribe"].(map[string]any); ok {
		if _, hasActive := unsubscribe["active"]; hasActive {
			form := url.Values{}
			mailgunSetBoolTrueFalse(form, "active", unsubscribe["active"])
			mailgunSetString(form, "html_footer", unsubscribe["htmlFooter"])
			mailgunSetString(form, "text_footer", unsubscribe["textFooter"])
			result, err := e.requestForm(ctx, credential, http.MethodPut,
				"/v3/domains/"+providers.JSEncode(domain)+"/tracking/unsubscribe", form)
			if err != nil {
				return nil, err
			}
			output["unsubscribe"] = result
		}
	}
	if len(output) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "At least one tracking setting must be provided.")
	}

	return output, nil
}

func mailgunDomainKind(input map[string]any) (string, string, error) {
	domain, err := providers.ProviderInputString(input, "domain")
	if err != nil {
		return "", "", err
	}
	kind, err := providers.ProviderInputString(input, "kind")
	if err != nil {
		return "", "", err
	}
	path, ok := mailgunSuppressionPaths[kind]
	if !ok {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "kind must be bounce, complaint, unsubscribe, or allowlist.")
	}

	return domain, path, nil
}

func mailgunDomainTemplate(input map[string]any) (string, string, error) {
	domain, err := providers.ProviderInputString(input, "domain")
	if err != nil {
		return "", "", err
	}
	templateName, err := providers.ProviderInputString(input, "templateName")
	if err != nil {
		return "", "", err
	}

	return domain, templateName, nil
}

func mailgunQuery(input map[string]any, mapping map[string]string) string {
	query := url.Values{}
	for inputKey, queryKey := range mapping {
		if value := input[inputKey]; value != nil {
			query.Set(queryKey, providers.ProviderQueryString(value))
		}
	}
	if len(query) == 0 {
		return ""
	}

	return "?" + query.Encode()
}

func mailgunOptionalString(input map[string]any, key string) string {
	return providers.ProviderOptionalString(input, key)
}

func mailgunSetString(form url.Values, key string, value any) {
	if text, ok := value.(string); ok && text != "" {
		form.Set(key, text)
	}
}

func mailgunSetStringArray(form url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			form.Add(key, text)
		}
	}
}

func mailgunSetBoolYes(form url.Values, key string, value any) {
	if flag, ok := value.(bool); ok && flag {
		form.Set(key, "yes")
	}
}

func mailgunSetBoolYesNo(form url.Values, key string, value any) {
	if flag, ok := value.(bool); ok {
		if flag {
			form.Set(key, "yes")
		} else {
			form.Set(key, "no")
		}
	}
}

func mailgunSetBoolTrueFalse(form url.Values, key string, value any) {
	if flag, ok := value.(bool); ok {
		if flag {
			form.Set(key, "true")
		} else {
			form.Set(key, "false")
		}
	}
}

func mailgunSetJSON(form url.Values, key string, value any) {
	if value == nil {
		return
	}
	encoded, err := json.Marshal(value)
	if err == nil {
		form.Set(key, string(encoded))
	}
}

func mailgunSetPrefixedRecord(form url.Values, prefix string, value any) {
	record, ok := value.(map[string]any)
	if !ok {
		return
	}
	for key, entry := range record {
		form.Set(prefix+key, providers.ProviderQueryString(entry))
	}
}
