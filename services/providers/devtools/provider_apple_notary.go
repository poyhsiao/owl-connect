package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	appleNotaryOrigin = "https://appstoreconnect.apple.com"
	appleNotaryLabel  = "Apple notary service"
)

type appleNotaryExecutor struct {
	client *http.Client
	origin string
	now    func() time.Time
}

func NewAppleNotaryExecutor() *appleNotaryExecutor {
	return &appleNotaryExecutor{client: http.DefaultClient, origin: appleNotaryOrigin, now: time.Now}
}

type appleNotaryCredential struct {
	keyID      string
	issuerID   string
	privateKey string
}

func readAppleNotaryCredential(credentials string) (appleNotaryCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return appleNotaryCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Apple Notary Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	cred := appleNotaryCredential{
		keyID:      values["keyId"],
		issuerID:   values["issuerId"],
		privateKey: strings.ReplaceAll(values["privateKey"], `\n`, "\n"),
	}
	if cred.keyID == "" || !strings.Contains(cred.privateKey, "-----BEGIN PRIVATE KEY-----") {
		return appleNotaryCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Apple Notary Connection credential needs keyId and a PKCS#8 privateKey.")
	}
	return cred, nil
}

func (e *appleNotaryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := readAppleNotaryCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "apple_notary.submit_software":
		name, err := providers.ProviderInputString(input, "submissionName")
		if err != nil {
			return nil, err
		}
		sha256, err := providers.ProviderInputString(input, "sha256")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"submissionName": name, "sha256": sha256}
		if urls, ok, err := providers.ProviderStringList(input, "notificationWebhookUrls"); err != nil {
			return nil, err
		} else if ok {
			notifications := make([]any, 0, len(urls))
			for _, target := range urls {
				notifications = append(notifications, map[string]any{"channel": "webhook", "target": target})
			}
			payload["notifications"] = notifications
		}
		method, path, body = http.MethodPost, "/notary/v2/submissions", map[string]any{"data": payload}
	case "apple_notary.get_submission_status", "apple_notary.get_submission_log":
		id, err := providers.ProviderInputString(input, "submissionId")
		if err != nil {
			return nil, err
		}
		method = http.MethodGet
		path = "/notary/v2/submissions/" + url.PathEscape(id)
		if req.ActionID == "apple_notary.get_submission_log" {
			path += "/logs"
		}
	case "apple_notary.list_submissions":
		method, path = http.MethodGet, "/notary/v2/submissions"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	claims := map[string]any{"aud": "appstoreconnect-v1"}
	if cred.issuerID != "" {
		claims["iss"] = cred.issuerID
	} else {
		claims["sub"] = "user"
	}
	now := time.Now()
	if e.now != nil {
		now = e.now()
	}
	jwt, err := providers.AppleES256JWT(cred.privateKey, cred.keyID, claims, 600, now)
	if err != nil {
		return nil, err
	}
	secrets := []string{cred.privateKey, strings.ReplaceAll(cred.privateKey, "\n", `\n`), jwt}

	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + jwt,
		"user-agent":    providers.ProviderUserAgent,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.origin + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(appleNotaryError(raw, status), secrets...)
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Apple notary service returned invalid JSON."), secrets...)
	}
	if req.ActionID == "apple_notary.list_submissions" {
		var items []map[string]any
		if err := json.Unmarshal(envelope.Data, &items); err != nil {
			return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Apple notary service returned invalid data."), secrets...)
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, appleNotarySubmission(item))
		}
		return map[string]any{"submissions": out}, nil
	}
	var resource map[string]any
	if err := json.Unmarshal(envelope.Data, &resource); err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Apple notary service returned invalid data."), secrets...)
	}
	attributes, _ := resource["attributes"].(map[string]any)
	if attributes == nil {
		attributes = map[string]any{}
	}

	switch req.ActionID {
	case "apple_notary.submit_software":
		if attributes["bucket"] == nil || attributes["object"] == nil {
			return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Apple notary service response missing upload credentials."), secrets...)
		}
		return map[string]any{
			"submissionId": resource["id"],
			"upload": map[string]any{
				"bucket":             attributes["bucket"],
				"object":             attributes["object"],
				"awsAccessKeyId":     attributes["awsAccessKeyId"],
				"awsSecretAccessKey": attributes["awsSecretAccessKey"],
				"awsSessionToken":    attributes["awsSessionToken"],
			},
		}, nil
	case "apple_notary.get_submission_status":
		return map[string]any{
			"submissionId": input["submissionId"],
			"submission":   appleNotarySubmission(resource),
		}, nil
	default:
		return map[string]any{
			"submissionId":    input["submissionId"],
			"developerLogUrl": attributes["developerLogUrl"],
		}, nil
	}
}

func appleNotarySubmission(resource map[string]any) map[string]any {
	attributes, _ := resource["attributes"].(map[string]any)
	if attributes == nil {
		attributes = map[string]any{}
	}
	return map[string]any{
		"id":          resource["id"],
		"name":        attributes["name"],
		"status":      attributes["status"],
		"createdDate": attributes["createdDate"],
	}
}

func appleNotaryError(raw []byte, status int) error {
	var payload struct {
		Error struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &payload)
	detail := strings.TrimSpace(payload.Error.Name + ": " + payload.Error.Description)
	if detail == ":" {
		detail = ""
	}
	if detail == "" {
		detail = providers.ProviderJSONErrorMessage(raw, "detail", "message")
	}
	if detail == "" {
		detail = fmt.Sprintf("%s request failed with HTTP %d", appleNotaryLabel, status)
	}
	return providers.ProviderStatusError(status, detail)
}
