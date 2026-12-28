package security

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const aliyunSTSAPIVersion = "2015-04-01"

type aliyunSTSExecutor struct {
	client  *http.Client
	baseURL string
	now     func() time.Time
}

func NewAliyunSTSExecutor() *aliyunSTSExecutor {
	return &aliyunSTSExecutor{client: http.DefaultClient, baseURL: "https://sts.aliyuncs.com/", now: time.Now}
}

func (e *aliyunSTSExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "aliyun_sts.assume_role" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	cred, err := aliyunSTSCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	roleArn := providers.ProviderOptionalString(input, "roleArn")
	if roleArn == "" {
		roleArn = strings.TrimSpace(cred["defaultRoleArn"])
	}
	if roleArn == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "roleArn is required when the connection has no defaultRoleArn.")
	}
	sessionName := providers.ProviderOptionalString(input, "roleSessionName")
	if sessionName == "" {
		sessionName = "oomol-connect"
	}
	params := map[string]string{
		"AccessKeyId":      cred["accessKeyId"],
		"Action":           "AssumeRole",
		"Format":           "JSON",
		"RoleArn":          roleArn,
		"RoleSessionName":  sessionName,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureNonce":   providers.RandomUUID(),
		"SignatureVersion": "1.0",
		"Timestamp":        aliyunSTSTimestamp(e.now),
		"Version":          aliyunSTSAPIVersion,
	}
	if duration, ok, err := providers.ProviderOptionalInt(input, "durationSeconds"); err != nil {
		return nil, err
	} else if ok {
		if duration < 900 || duration > 43200 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "durationSeconds must be between 900 and 43200.")
		}
		params["DurationSeconds"] = strconv.Itoa(duration)
	}
	if policy := providers.ProviderOptionalString(input, "policy"); policy != "" {
		params["Policy"] = policy
	}
	body := aliyunSTSSignedBody(params, cred["accessKeySecret"])
	secret := cred["accessKeySecret"]
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL,
		RawBody: body,
		Headers: map[string]string{"accept": "application/json", "content-type": "application/x-www-form-urlencoded"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	var payload struct {
		Credentials struct {
			AccessKeyId     string `json:"AccessKeyId"`
			AccessKeySecret string `json:"AccessKeySecret"`
			SecurityToken   string `json:"SecurityToken"`
			Expiration      string `json:"Expiration"`
		} `json:"Credentials"`
		AssumedRoleUser *struct {
			Arn           string `json:"Arn"`
			AssumedRoleID string `json:"AssumedRoleId"`
		} `json:"AssumedRoleUser"`
		Code      string `json:"Code"`
		Message   string `json:"Message"`
		RequestID string `json:"RequestId"`
	}
	decodeErr := json.Unmarshal(raw, &payload)
	if status < 200 || status >= 300 {
		message := fmt.Sprintf("aliyun_sts AssumeRole failed: %s: %s", aliyunSTSValue(payload.Code, "unknown"), aliyunSTSValue(payload.Message, http.StatusText(status)))
		if status == 400 || status == http.StatusUnauthorized || status == http.StatusForbidden {
			status = http.StatusBadRequest
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "aliyun_sts returned invalid JSON."), secret)
	}
	c := payload.Credentials
	if c.AccessKeyId == "" || c.AccessKeySecret == "" || c.SecurityToken == "" || c.Expiration == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "aliyun_sts response missing temporary credentials.")
	}
	out := map[string]any{
		"accessKeyId":     c.AccessKeyId,
		"accessKeySecret": c.AccessKeySecret,
		"securityToken":   c.SecurityToken,
		"expiration":      c.Expiration,
		"requestId":       providers.ProviderNullableString(payload.RequestID),
		"assumedRoleUser": nil,
	}
	if payload.AssumedRoleUser != nil {
		out["assumedRoleUser"] = map[string]any{
			"arn":           providers.ProviderNullableString(payload.AssumedRoleUser.Arn),
			"assumedRoleId": providers.ProviderNullableString(payload.AssumedRoleUser.AssumedRoleID),
		}
	}
	return out, nil
}

func aliyunSTSCredential(credentials string) (map[string]string, error) {
	var raw map[string]any
	if strings.TrimSpace(credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Alibaba Cloud STS Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Alibaba Cloud STS Connection credential must be a JSON object.")
	}
	values := map[string]string{}
	for key, value := range raw {
		if text, ok := value.(string); ok {
			values[key] = text
		}
	}
	if strings.TrimSpace(values["accessKeyId"]) == "" || strings.TrimSpace(values["accessKeySecret"]) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Alibaba Cloud STS Connection credential needs accessKeyId and accessKeySecret.")
	}
	return values, nil
}

func aliyunSTSValue(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func aliyunSTSTimestamp(now func() time.Time) string {
	if now == nil {
		now = time.Now
	}
	iso := now().UTC().Format(time.RFC3339Nano)
	if dot := strings.LastIndexByte(iso, '.'); dot >= 0 {
		return iso[:dot] + "Z"
	}
	return iso
}

func aliyunSTSEncode(value string) string {
	var out strings.Builder
	for i := range len(value) {
		b := value[i]
		if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-' || b == '_' || b == '.' || b == '~' {
			out.WriteByte(b)
		} else {
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}

func aliyunSTSSignedBody(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, aliyunSTSEncode(key)+"="+aliyunSTSEncode(params[key]))
	}
	toSign := "POST&%2F&" + aliyunSTSEncode(strings.Join(pairs, "&"))
	mac := hmac.New(sha1.New, []byte(secret+"&"))
	_, _ = mac.Write([]byte(toSign))
	params["Signature"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	keys = append(keys, "Signature")
	sort.Strings(keys)
	signed := make([]string, 0, len(keys))
	for _, key := range keys {
		signed = append(signed, aliyunSTSEncode(key)+"="+aliyunSTSEncode(params[key]))
	}
	return strings.Join(signed, "&")
}
