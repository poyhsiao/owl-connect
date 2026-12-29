package security

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const awsSTSVersion = "2011-06-15"

type awsSTSExecutor struct {
	client  *http.Client
	baseURL string
	now     func() time.Time
}

func NewAWSSTSExecutor() *awsSTSExecutor {
	return &awsSTSExecutor{client: http.DefaultClient, baseURL: "https://sts.amazonaws.com/", now: time.Now}
}

func (e *awsSTSExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "aws_sts.assume_role" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	values := map[string]string{}
	if strings.TrimSpace(req.Credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(req.Credentials), &raw); err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "AWS STS Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	accessKeyID, secretAccessKey := values["accessKeyId"], values["secretAccessKey"]
	if accessKeyID == "" || secretAccessKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "AWS STS Connection credential needs accessKeyId and secretAccessKey.")
	}
	sessionToken := values["sessionToken"]
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	roleArn := providers.ProviderOptionalString(input, "roleArn")
	if roleArn == "" {
		roleArn = values["defaultRoleArn"]
	}
	if roleArn == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "roleArn is required when the connection has no defaultRoleArn.")
	}
	region := providers.ProviderOptionalString(input, "region")
	if region == "" {
		region = values["region"]
	}
	if region == "" {
		region = "ap-southeast-1"
	}
	if !awsSTSValidRegion(region) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "region must be a valid AWS region identifier.")
	}
	params := url.Values{
		"Action":          {"AssumeRole"},
		"Version":         {awsSTSVersion},
		"RoleArn":         {roleArn},
		"RoleSessionName": {awsSTSValue(input, "roleSessionName", "oomol-connect")},
	}
	if duration, ok, err := providers.ProviderOptionalInt(input, "durationSeconds"); err != nil {
		return nil, err
	} else if ok {
		if duration < 900 || duration > 43200 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "durationSeconds must be between 900 and 43200.")
		}
		params.Set("DurationSeconds", strconv.Itoa(duration))
	}
	for _, field := range []string{"policy", "externalId", "serialNumber", "tokenCode", "sourceIdentity"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			key := field
			if field == "policy" {
				key = "Policy"
			} else {
				key = strings.ToUpper(field[:1]) + field[1:]
			}
			params.Set(key, value)
		}
	}
	if err := awsSTSAddMembers(params, input); err != nil {
		return nil, err
	}
	body := params.Encode()
	target := e.baseURL
	if target == "" {
		target = "https://sts." + region + ".amazonaws.com/"
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "AWS STS endpoint is invalid.")
	}
	parsed.RawQuery = ""
	now := time.Now()
	if e.now != nil {
		now = e.now()
	}
	headers := providers.AWSSigV4Sign(http.Header{
		"content-type": {"application/x-www-form-urlencoded; charset=utf-8"},
	}, http.MethodPost, parsed, accessKeyID, secretAccessKey, sessionToken, region, "sts",
		providers.AWSSHA256Hex([]byte(body)), now)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: parsed.String(), Headers: providers.AWSHeaderStrings(headers), RawBody: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secretAccessKey, sessionToken)
	}
	if status < 200 || status >= 300 {
		code, message := awsSTSError(raw)
		detail := fmt.Sprintf("aws_sts AssumeRole failed: %s: %s", code, message)
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), secretAccessKey, sessionToken)
	}
	var envelope struct {
		AssumeRoleResult struct {
			Credentials struct {
				AccessKeyID     string `xml:"AccessKeyId"`
				SecretAccessKey string `xml:"SecretAccessKey"`
				SessionToken    string `xml:"SessionToken"`
				Expiration      string `xml:"Expiration"`
			} `xml:"Credentials"`
			AssumedRoleUser *struct {
				Arn           string `xml:"Arn"`
				AssumedRoleID string `xml:"AssumedRoleId"`
			} `xml:"AssumedRoleUser"`
			PackedPolicySize *int   `xml:"PackedPolicySize"`
			SourceIdentity   string `xml:"SourceIdentity"`
		} `xml:"AssumeRoleResult"`
		ResponseMetadata struct {
			RequestID string `xml:"RequestId"`
		} `xml:"ResponseMetadata"`
	}
	if err := xml.Unmarshal(raw, &envelope); err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "aws_sts returned invalid XML."), secretAccessKey, sessionToken)
	}
	c := envelope.AssumeRoleResult.Credentials
	if c.AccessKeyID == "" || c.SecretAccessKey == "" || c.SessionToken == "" || c.Expiration == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "aws_sts response missing temporary credentials.")
	}
	var assumed any
	if user := envelope.AssumeRoleResult.AssumedRoleUser; user != nil {
		assumed = map[string]any{"arn": user.Arn, "assumedRoleId": user.AssumedRoleID}
	}
	return map[string]any{
		"accessKeyId":     c.AccessKeyID,
		"secretAccessKey": c.SecretAccessKey,
		"sessionToken":    c.SessionToken,
		"expiration":      c.Expiration,
		"requestId":       providers.ProviderNullableString(envelope.ResponseMetadata.RequestID),
		"assumedRoleUser": assumed,
		"packedPolicySize": func() any {
			if envelope.AssumeRoleResult.PackedPolicySize == nil {
				return nil
			}
			return *envelope.AssumeRoleResult.PackedPolicySize
		}(),
		"sourceIdentity": providers.ProviderNullableString(envelope.AssumeRoleResult.SourceIdentity),
	}, nil
}

func awsSTSValue(input map[string]any, key, fallback string) string {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		return value
	}
	return fallback
}

func awsSTSAddMembers(params url.Values, input map[string]any) error {
	for _, spec := range []struct {
		field string
		key   string
		value string
	}{
		{"policyArns", "PolicyArns.member.%d.arn", "arn"},
		{"tags", "Tags.member.%d.Key", "key"},
	} {
		items, ok, err := providers.ProviderOptionalList(input, spec.field)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		for i, raw := range items {
			record, ok := raw.(map[string]any)
			if !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s[%d] must be an object.", spec.field, i)
			}
			value := providers.ProviderOptionalString(record, spec.value)
			if value == "" {
				return contract.Errorf(contract.ErrInvalidInput, "%s[%d].%s is required.", spec.field, i, spec.value)
			}
			params.Set(fmt.Sprintf(spec.key, i+1), value)
			if spec.field == "tags" {
				params.Set(fmt.Sprintf("Tags.member.%d.Value", i+1), providers.ProviderOptionalString(record, "value"))
			}
		}
	}
	keys, ok, err := providers.ProviderOptionalStrings(input, "transitiveTagKeys")
	if err != nil {
		return err
	}
	if ok {
		for i, key := range keys {
			params.Set(fmt.Sprintf("TransitiveTagKeys.member.%d", i+1), key)
		}
	}
	return nil
}

func awsSTSValidRegion(region string) bool {
	for i := range len(region) {
		c := region[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return len(region) >= 2
}

func awsSTSError(raw []byte) (string, string) {
	var envelope struct {
		Error struct {
			Code    string `xml:"Code"`
			Message string `xml:"Message"`
		} `xml:"Error"`
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	if err := xml.Unmarshal(raw, &envelope); err == nil {
		code := envelope.Error.Code
		if code == "" {
			code = envelope.Code
		}
		message := envelope.Error.Message
		if message == "" {
			message = envelope.Message
		}
		if code != "" || message != "" {
			if code == "" {
				code = "unknown"
			}
			if message == "" {
				message = "STS request failed"
			}
			return code, message
		}
	}
	return "unknown", strings.TrimSpace(string(raw))
}
