package providers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const awsUnsignedPayload = "UNSIGNED-PAYLOAD"

// AWSSHA256Hex returns the lowercase hex SHA-256 digest of data.
func AWSSHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// AWSSigV4Encode encodes one value with the RFC 3986 rules AWS SigV4 uses.
func AWSSigV4Encode(value string) string {
	var b strings.Builder
	for i := range len(value) {
		c := value[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// AWSSigV4EncodeObjectKey encodes an S3 object key, preserving '/' delimiters.
func AWSSigV4EncodeObjectKey(key string) string {
	parts := strings.Split(key, "/")
	for i, part := range parts {
		parts[i] = AWSSigV4Encode(part)
	}
	return strings.Join(parts, "/")
}

// AWSSigV4CanonicalQuery sorts and RFC 3986 encodes query parameters.
func AWSSigV4CanonicalQuery(query url.Values) string {
	type pair struct{ key, value string }
	items := make([]pair, 0, len(query))
	for key, values := range query {
		for _, value := range values {
			items = append(items, pair{AWSSigV4Encode(key), AWSSigV4Encode(value)})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].key == items[j].key {
			return items[i].value < items[j].value
		}
		return items[i].key < items[j].key
	})
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, item.key+"="+item.value)
	}
	return strings.Join(parts, "&")
}

// AWSHMACSHA256 returns the raw HMAC-SHA256 digest of value with key.
func AWSHMACSHA256(key []byte, value string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func awsSigV4SigningKey(secret, dateStamp, region, service string) []byte {
	kDate := AWSHMACSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := AWSHMACSHA256(kDate, region)
	kService := AWSHMACSHA256(kRegion, service)

	return AWSHMACSHA256(kService, "aws4_request")
}

func awsSigV4Signature(secret, dateStamp, region, service, canonicalRequest string) string {
	kSigning := awsSigV4SigningKey(secret, dateStamp, region, service)
	return hex.EncodeToString(AWSHMACSHA256(kSigning, "AWS4-HMAC-SHA256\n"+canonicalRequest))
}

func awsSigV4Scope(dateStamp, region, service string) string {
	return dateStamp + "/" + region + "/" + service + "/aws4_request"
}

func awsSigV4CanonicalHeaders(headers http.Header, host string) (string, string) {
	values := map[string]string{}
	for key, list := range headers {
		if len(list) > 0 {
			values[strings.ToLower(key)] = strings.Join(list, ",")
		}
	}
	values["host"] = host
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var canonical strings.Builder
	for _, key := range keys {
		canonical.WriteString(key)
		canonical.WriteByte(':')
		canonical.WriteString(strings.Join(strings.Fields(values[key]), " "))
		canonical.WriteByte('\n')
	}
	return canonical.String(), strings.Join(keys, ";")
}

// AWSSigV4Sign adds SigV4 Authorization headers to headers for one request.
// The URL's query must already be canonicalized via AWSSigV4CanonicalQuery.
func AWSSigV4Sign(headers http.Header, method string, target *url.URL, accessKeyID, secretAccessKey, sessionToken, region, service, payloadHash string, now time.Time) http.Header {
	now = now.UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := awsSigV4Scope(dateStamp, region, service)
	out := headers.Clone()
	if out == nil {
		out = http.Header{}
	}
	out.Set("host", target.Host)
	out.Set("x-amz-date", amzDate)
	if sessionToken != "" {
		out.Set("x-amz-security-token", sessionToken)
	}
	canonicalHeaders, signedHeaders := awsSigV4CanonicalHeaders(out, target.Host)
	canonicalRequest := strings.Join([]string{
		method,
		target.EscapedPath(),
		target.RawQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	signature := awsSigV4Signature(secretAccessKey, dateStamp, region, service, canonicalRequest)
	out.Set("authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKeyID, scope, signedHeaders, signature))
	return out
}

// AWSHeaderStrings flattens http.Header into the single-value map used by
// ProviderCall.
func AWSHeaderStrings(headers http.Header) map[string]string {
	out := make(map[string]string, len(headers))
	for key, values := range headers {
		if len(values) > 0 {
			out[key] = values[0]
		}
	}
	return out
}

// AWSSigV4Presign builds a SigV4 query-string presigned URL.
func AWSSigV4Presign(method string, target *url.URL, accessKeyID, secretAccessKey, sessionToken, region, service string, expiresSeconds int, now time.Time) string {
	now = now.UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := awsSigV4Scope(dateStamp, region, service)
	headers := http.Header{}
	canonicalHeaders, signedHeaders := awsSigV4CanonicalHeaders(headers, target.Host)
	query := url.Values{}
	query.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	query.Set("X-Amz-Credential", accessKeyID+"/"+scope)
	query.Set("X-Amz-Date", amzDate)
	query.Set("X-Amz-Expires", fmt.Sprintf("%d", expiresSeconds))
	query.Set("X-Amz-SignedHeaders", signedHeaders)
	if sessionToken != "" {
		query.Set("X-Amz-Security-Token", sessionToken)
	}
	canonicalQuery := AWSSigV4CanonicalQuery(query)
	canonicalRequest := strings.Join([]string{
		method,
		target.EscapedPath(),
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		awsUnsignedPayload,
	}, "\n")
	signature := awsSigV4Signature(secretAccessKey, dateStamp, region, service, canonicalRequest)
	signed := *target
	signed.RawQuery = canonicalQuery + "&X-Amz-Signature=" + signature
	return signed.String()
}
