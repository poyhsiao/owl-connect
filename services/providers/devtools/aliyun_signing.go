package devtools

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

type aliyunCustomCredential struct {
	values map[string]string
	label  string
}

func decodeAliyunCredentialJSON(credentials string, target any) error {
	return json.Unmarshal([]byte(credentials), target)
}

func md5Sum(value []byte) [16]byte {
	return md5.Sum(value)
}

func parseAliyunCustomCredential(credentials, label string, required ...string) (*aliyunCustomCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := decodeAliyunCredentialJSON(credentials, &raw); err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s Connection credential must be a JSON object.", label)
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = text
			}
		}
	}
	for _, key := range required {
		if strings.TrimSpace(values[key]) == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s Connection credential needs %s.", label, key)
		}
	}
	return &aliyunCustomCredential{values: values, label: label}, nil
}

func (c *aliyunCustomCredential) secrets() []string {
	out := []string{}
	for _, key := range []string{"accessKeySecret", "secretAccessKey", "securityToken", "apiPassword"} {
		if value := strings.TrimSpace(c.values[key]); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func (c *aliyunCustomCredential) redact(err error) error {
	if err == nil {
		return nil
	}
	return providers.ProviderRedactAll(err, c.secrets()...)
}

func aliyunRequiredInput(input map[string]any, name string) (string, error) {
	value, ok := input[name].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	return value, nil
}

func aliyunOptionalString(input map[string]any, name string) string {
	value, _ := input[name].(string)
	return strings.TrimSpace(value)
}

func aliyunOptionalInt(input map[string]any, name string, def, min, max int) (int, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return def, nil
	}
	n, ok := providers.ProviderInteger(value)
	if !ok || n < min || n > max {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer between %d and %d.", name, min, max)
	}
	return n, nil
}

func aliyunPercentEncode(value string) string {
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

func aliyunSHA256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func aliyunHMACSHA256Hex(secret, value string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

func aliyunHMACSHA1Base64(secret, value string) string {
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(value))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// aliyunACS3Sign signs an ACS3-HMAC-SHA256 Alibaba Cloud OpenAPI request.
func aliyunACS3Sign(method, endpoint, path string, query url.Values, accessKeyID, accessKeySecret, securityToken, action, version string, now time.Time, nonce string) (url.Values, map[string]string) {
	contentHash := aliyunSHA256Hex("")
	headers := map[string]string{
		"host":                  endpoint,
		"x-acs-action":          action,
		"x-acs-content-sha256":  contentHash,
		"x-acs-date":            now.UTC().Format("2006-01-02T15:04:05Z"),
		"x-acs-signature-nonce": nonce,
		"x-acs-version":         version,
	}
	if securityToken != "" {
		headers["x-acs-security-token"] = securityToken
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	signedHeaders := strings.Join(names, ";")
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(strings.TrimSpace(headers[name]))
		canonicalHeaders.WriteByte('\n')
	}
	pairs := []string{}
	for key, values := range query {
		for _, value := range values {
			pairs = append(pairs, aliyunPercentEncode(key)+"="+aliyunPercentEncode(value))
		}
	}
	sort.Strings(pairs)
	canonicalRequest := strings.Join([]string{
		method,
		path,
		strings.Join(pairs, "&"),
		canonicalHeaders.String(),
		signedHeaders,
		contentHash,
	}, "\n")
	signature := aliyunHMACSHA256Hex(accessKeySecret, "ACS3-HMAC-SHA256\n"+aliyunSHA256Hex(canonicalRequest))
	headers["authorization"] = "ACS3-HMAC-SHA256 Credential=" + accessKeyID + ",SignedHeaders=" + signedHeaders + ",Signature=" + signature
	return query, headers
}

type aliyunSignedHeaders struct {
	Headers map[string]string
	Body    []byte
}

// aliyunSLSAuthorization signs an SLS v1 HMAC-SHA1 request.
func aliyunSLSAuthorization(method, path string, query url.Values, body []byte, accessKeyID, accessKeySecret, securityToken string, now time.Time) aliyunSignedHeaders {
	date := now.UTC().Format(http.TimeFormat)
	headers := map[string]string{
		"date":                  date,
		"x-log-apiversion":      "0.6.0",
		"x-log-signaturemethod": "hmac-sha1",
		"x-log-bodyrawsize":     strconv.Itoa(len(body)),
		"x-log-date":            date,
	}
	if len(body) > 0 {
		contentMD5 := fmt.Sprintf("%X", md5Sum(body))
		headers["content-md5"] = contentMD5
	}
	if securityToken != "" {
		headers["x-acs-security-token"] = securityToken
	}
	canonicalHeaders := []string{}
	for name, value := range headers {
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, "x-log-") || strings.HasPrefix(lower, "x-acs-") {
			canonicalHeaders = append(canonicalHeaders, lower+":"+strings.TrimSpace(value)+"\n")
		}
	}
	sort.Strings(canonicalHeaders)
	resource := path
	if len(query) > 0 {
		pairs := []string{}
		for key, values := range query {
			for _, value := range values {
				pairs = append(pairs, key+"="+value)
			}
		}
		sort.Strings(pairs)
		resource += "?" + strings.Join(pairs, "&")
	}
	canonical := strings.Join([]string{
		strings.ToUpper(method),
		headers["content-md5"],
		headers["content-type"],
		date,
		strings.Join(canonicalHeaders, ""),
		resource,
	}, "\n")
	headers["authorization"] = "LOG " + accessKeyID + ":" + aliyunHMACSHA1Base64(accessKeySecret, canonical)
	return aliyunSignedHeaders{Headers: headers, Body: body}
}

// aliyunOSSAuthorization signs an OSS v1 HMAC-SHA1 request.
func aliyunOSSAuthorization(method, canonicalResource string, query url.Values, body []byte, contentType string, accessKeyID, accessKeySecret, securityToken string, now time.Time) map[string]string {
	date := now.UTC().Format(http.TimeFormat)
	contentMD5 := ""
	if len(body) > 0 {
		contentMD5 = fmt.Sprintf("%X", md5Sum(body))
	}
	headers := map[string]string{
		"date":       date,
		"user-agent": "oomol-connect",
	}
	if contentType != "" {
		headers["content-type"] = contentType
	}
	if securityToken != "" {
		headers["x-oss-security-token"] = securityToken
	}
	ossHeaders := []string{}
	for name, value := range headers {
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, "x-oss-") {
			ossHeaders = append(ossHeaders, lower+":"+strings.TrimSpace(value)+"\n")
		}
	}
	sort.Strings(ossHeaders)
	subResources := []string{}
	for key, values := range query {
		if aliyunOSSSignedSubresources[key] {
			for _, value := range values {
				if value == "" {
					subResources = append(subResources, key)
				} else {
					subResources = append(subResources, key+"="+value)
				}
			}
		}
	}
	sort.Strings(subResources)
	resource := canonicalResource
	if len(subResources) > 0 {
		resource += "?" + strings.Join(subResources, "&")
	}
	canonical := strings.Join([]string{
		strings.ToUpper(method),
		contentMD5,
		contentType,
		date,
		strings.Join(ossHeaders, ""),
		resource,
	}, "\n")
	headers["authorization"] = "OSS " + accessKeyID + ":" + aliyunHMACSHA1Base64(accessKeySecret, canonical)
	if contentMD5 != "" {
		headers["content-md5"] = contentMD5
	}
	return headers
}

var aliyunOSSSignedSubresources = map[string]bool{
	"acl": true, "append": true, "bucketInfo": true, "callback": true, "callback-var": true,
	"cname": true, "comp": true, "continuation-token": true, "cors": true, "delete": true,
	"encryption": true, "endTime": true, "img": true, "inventory": true, "inventoryId": true,
	"lifecycle": true, "live": true, "location": true, "logging": true, "objectMeta": true,
	"partNumber": true, "policy": true, "position": true, "qos": true, "referer": true,
	"replication": true, "replicationLocation": true, "replicationProgress": true,
	"requestPayment": true, "response-cache-control": true, "response-content-disposition": true,
	"response-content-encoding": true, "response-content-language": true, "response-content-type": true,
	"response-expires": true, "restore": true, "security-token": true, "sequential": true,
	"start-after": true, "startTime": true, "status": true, "style": true, "styleName": true,
	"symlink": true, "tagging": true, "uploadId": true, "uploads": true, "versionId": true,
	"versioning": true, "vod": true, "website": true, "worm": true, "wormExtend": true,
	"wormId": true, "x-oss-process": true, "x-oss-traffic-limit": true, "max-keys": true,
	"prefix": true, "marker": true, "delimiter": true, "fetch-owner": true, "list-type": true,
}

// aliyunRPCSignedBody produces the signed form body for Alibaba Cloud RPC APIs.
func aliyunRPCSignedBody(params map[string]string, accessKeySecret string) string {
	pairs := make([]string, 0, len(params))
	for key, value := range params {
		pairs = append(pairs, aliyunPercentEncode(key)+"="+aliyunPercentEncode(value))
	}
	sort.Strings(pairs)
	canonical := strings.Join(pairs, "&")
	toSign := "POST&%2F&" + aliyunPercentEncode(canonical)
	params["Signature"] = aliyunHMACSHA1Base64(accessKeySecret+"&", toSign)
	signed := make([]string, 0, len(params))
	for key, value := range params {
		signed = append(signed, aliyunPercentEncode(key)+"="+aliyunPercentEncode(value))
	}
	sort.Strings(signed)
	return strings.Join(signed, "&")
}

func aliyunJSONError(raw []byte, status int, label, secret string) error {
	message := aliyunExtractErrorMessage(raw)
	if message == "" {
		message = fmt.Sprintf("%s request failed with HTTP %d.", label, status)
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}

func aliyunExtractErrorMessage(raw []byte) string {
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err == nil {
		for _, key := range []string{"Message", "message", "Code", "code", "detail"} {
			text, _ := record[key].(string)
			if strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if start := strings.Index(string(raw), "<Message>"); start >= 0 {
		rest := string(raw)[start+len("<Message>"):]
		if end := strings.Index(rest, "</Message>"); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
	}
	return providers.ProviderExtractErrorMessage(raw)
}
