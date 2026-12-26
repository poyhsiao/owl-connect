package finance

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const creditRepairCloudAPIBaseURL = "https://app.creditrepaircloud.com/api"

type creditRepairCloudExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCreditRepairCloudExecutor() *creditRepairCloudExecutor {
	return &creditRepairCloudExecutor{client: http.DefaultClient, baseURL: creditRepairCloudAPIBaseURL}
}

type creditRepairCloudActionSpec struct {
	path        string
	rootElement string
	view        bool
}

var creditRepairCloudActions = map[string]creditRepairCloudActionSpec{
	"credit_repair_cloud.insert_lead_client": {"/lead/insertRecord", "lead", false},
	"credit_repair_cloud.update_lead_client": {"/lead/updateRecord", "lead", false},
	"credit_repair_cloud.delete_lead_client": {"/lead/deleteRecord", "client", false},
	"credit_repair_cloud.view_lead_client":   {"/lead/viewRecord", "client", true},
	"credit_repair_cloud.insert_affiliate":   {"/affiliate/insertRecord", "affiliate", false},
	"credit_repair_cloud.update_affiliate":   {"/affiliate/updateRecord", "affiliate", false},
	"credit_repair_cloud.delete_affiliate":   {"/affiliate/deleteRecord", "affiliate", false},
	"credit_repair_cloud.view_affiliate":     {"/affiliate/viewRecord", "affiliate", true},
}

func (e *creditRepairCloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := creditRepairCloudActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Credit Repair Cloud", providers.APIKeyQuery("apiauthkey"))
	if err != nil {
		return nil, err
	}
	var credential struct {
		SecretKey string `json:"secretKey"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Credit Repair Cloud Connection credential must be JSON with apiKey and secretKey.")
	}
	secretKey := strings.TrimSpace(credential.SecretKey)
	if secretKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Credit Repair Cloud Connection credential needs a secretKey.")
	}

	recordInput, _ := req.Input["record"].(map[string]any)
	if recordInput == nil {
		recordInput = map[string]any{}
	}
	fields := map[string]string{}
	if id, ok := req.Input["id"].(string); ok && strings.TrimSpace(id) != "" {
		fields["id"] = strings.TrimSpace(id)
	}
	for key, value := range recordInput {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			fields[key] = text
		}
	}
	if len(fields) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide id or a non-empty record.")
	}
	xmlData, err := creditRepairBuildXML(spec.rootElement, fields)
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + spec.path
	query := url.Values{"apiauthkey": {auth.QueryValue}, "secretkey": {secretKey}}
	target += "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		RawBody: url.Values{"xmlData": {xmlData}}.Encode(),
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded;charset=UTF-8"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := creditRepairParseXML(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(creditRepairTrimmed(string(raw)), secret))
		}
		return nil, err
	}
	response, _ := payload["response"].(map[string]any)
	if response == nil {
		response = payload
	}
	result, _ := response["result"].(map[string]any)
	errors, _ := result["errors"].(map[string]any)
	if errors == nil {
		errors, _ = response["errors"].(map[string]any)
	}
	success := errors == nil && creditRepairSuccess(creditRepairFirst(response, "success"))
	code := creditRepairFirst(response, "code", "error_no")
	if code == "" && result != nil {
		code = creditRepairFirst(result, "code", "error_no")
	}
	if errors != nil {
		code = creditRepairFirst(errors, "error_no")
	}
	message := creditRepairFirst(response, "message", "error_message")
	if message == "" && result != nil {
		message = creditRepairFirst(result, "message", "error_message")
	}
	if errors != nil && message == "" {
		message = creditRepairFirst(errors, "error_message")
	}
	redactMsg := func(text string) string {
		return providers.ProviderRedactKey(providers.ProviderRedactKey(text, secret), secretKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, redactMsg(message))
	}
	if !success {
		mappedStatus := http.StatusBadGateway
		if code == "4409" {
			mappedStatus = http.StatusTooManyRequests
		} else if code == "4405" || code == "4406" || code == "4411" {
			mappedStatus = http.StatusUnauthorized
		} else if creditRepairInvalidInputCode(code) {
			mappedStatus = http.StatusBadRequest
		}
		if message == "" {
			message = "Credit Repair Cloud returned error " + code
		}
		return nil, providers.ProviderStatusError(mappedStatus, redactMsg(message))
	}

	out := map[string]any{"success": true, "code": code, "message": message, "raw": payload}
	if spec.view {
		record := creditRepairFindRecord(response, result)
		if record == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Credit Repair Cloud response missing record.")
		}
		out["record"] = record
	} else {
		id := creditRepairFirst(response, "id")
		if id == "" && result != nil {
			id = creditRepairFirst(result, "id", "record_id")
		}
		out["id"] = id
	}
	return out, nil
}

var creditRepairXMLKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

func creditRepairBuildXML(root string, fields map[string]string) (string, error) {
	var builder strings.Builder
	builder.WriteString("<crcloud><" + root + ">")
	for key, value := range fields {
		if !creditRepairXMLKey.MatchString(key) {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is not a valid XML field name.", key)
		}
		builder.WriteString("<" + key + ">")
		if err := xml.EscapeText(&builder, []byte(value)); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "Record field %s cannot be encoded.", key)
		}
		builder.WriteString("</" + key + ">")
	}
	builder.WriteString("</" + root + "></crcloud>")
	return builder.String(), nil
}

type creditRepairFrame struct {
	name  string
	node  map[string]any
	chars strings.Builder
}

func creditRepairParseXML(raw []byte) (map[string]any, error) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	stack := []creditRepairFrame{{name: "", node: map[string]any{}}}
	for {
		token, err := decoder.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return nil, contract.Errorf(contract.ErrProviderRequest, "Credit Repair Cloud returned malformed XML.")
		}
		switch typed := token.(type) {
		case xml.StartElement:
			parent := &stack[len(stack)-1]
			node := map[string]any{}
			if existing, exists := parent.node[typed.Name.Local]; exists {
				if list, ok := existing.([]any); ok {
					parent.node[typed.Name.Local] = append(list, node)
				} else {
					parent.node[typed.Name.Local] = []any{existing, node}
				}
			} else {
				parent.node[typed.Name.Local] = node
			}
			stack = append(stack, creditRepairFrame{name: typed.Name.Local, node: node})
		case xml.CharData:
			stack[len(stack)-1].chars.Write(typed)
		case xml.EndElement:
			top := stack[len(stack)-1]
			if text := strings.TrimSpace(top.chars.String()); text != "" {
				top.node["#text"] = text
			}
			if len(stack) == 1 {
				continue
			}
			stack = stack[:len(stack)-1]
			parent := &stack[len(stack)-1]
			if value, exists := parent.node[top.name]; exists {
				if node, ok := value.(map[string]any); ok && len(node) == 1 {
					if text, ok := node["#text"].(string); ok {
						parent.node[top.name] = text
					}
				}
			}
		}
	}
	return stack[0].node, nil
}

func creditRepairSuccess(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "1", "success":
		return true
	default:
		return false
	}
}

func creditRepairInvalidInputCode(code string) bool {
	switch code {
	case "4401", "4402", "4403", "4404", "4407", "4410", "4413", "4416", "4417":
		return true
	default:
		return false
	}
}

func creditRepairFirst(record map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := creditRepairAsString(record[key]); value != "" {
			return value
		}
	}
	return ""
}

func creditRepairAsString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		return creditRepairAsString(typed["#text"])
	default:
		return ""
	}
}

func creditRepairTrimmed(value string) string {
	text := strings.TrimSpace(value)
	if idx := strings.Index(text, ">"); idx >= 0 && strings.HasPrefix(text, "<?xml") {
		return strings.TrimSpace(text[idx+1:])
	}
	return text
}

func creditRepairFindRecord(response, result map[string]any) map[string]any {
	candidates := []map[string]any{}
	if result != nil {
		for _, key := range []string{"client", "lead", "affiliate", "record", ""} {
			if key == "" {
				candidates = append(candidates, result)
			} else if value, ok := result[key].(map[string]any); ok {
				candidates = append(candidates, value)
			}
		}
	}
	for _, key := range []string{"client", "lead", "affiliate", "record"} {
		if value, ok := response[key].(map[string]any); ok {
			candidates = append(candidates, value)
		}
	}
	for _, candidate := range candidates {
		if candidate != nil {
			if _, hasErrors := candidate["errors"]; !hasErrors {
				return candidate
			}
		}
	}
	return nil
}
