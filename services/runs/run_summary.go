package runs

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"app/models"
	"app/services/contract"
)

// Bounds for the summaries stored on a Run: a run is an audit record, so
// summaries stay small, redacted, and safe to read from the console.
const (
	runSummaryMaxNodes      = 256
	runSummaryMaxBytes      = 16 * 1024
	runSummaryMaxDepth      = 4
	runSummaryMaxString     = 256
	runSummaryMaxArrayItems = 20
	runSummaryMaxObjectKeys = 50
	runSummaryRedacted      = "[redacted]"
	runSummaryTruncated     = "[truncated]"
	runSummaryUnavailable   = "[unavailable]"
	runSummaryRedactedURL   = "[redacted-url]"
)

var (
	runSensitiveKey     = regexp.MustCompile(`(?i)access[-_]?key|account[-_]?key|api[-_]?key|authorization|client[-_]?secret|cookie|credential|password|private[-_]?key|refresh[-_]?token|secret|session|signature|token`)
	runSensitiveContext = regexp.MustCompile(`(?i)(^|\.)(cookies?|credentials?|headers?|secrets?)(\.|$)`)
	runCredentialValue  = regexp.MustCompile(`(?i)^(?:Basic|Bearer)\s+\S+|^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)
	runSensitiveURL     = regexp.MustCompile(`(?i)callback|download|presigned|signed|temporary|webhook`)
	runURLAuthority     = regexp.MustCompile(`(?i)^(?:[a-z][a-z0-9+.-]*:)?//`)
)

// summarizeForRunLog bounds one value into the summary kept on a Run. It
// never writes plaintext credentials: sensitive keys and credential-shaped
// strings are replaced, and URLs keep only their origin.
func summarizeForRunLog(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return runSummaryUnavailable
	}
	if len(b) > runSummaryMaxBytes {
		return runSummaryTruncated
	}
	var decoded any
	if err := json.Unmarshal(b, &decoded); err != nil {
		return runSummaryUnavailable
	}
	s := &runSummarizer{}
	out := s.value(decoded, 0, "")
	encoded, err := json.Marshal(out)
	if err != nil {
		return runSummaryUnavailable
	}

	return string(encoded)
}

// applyRunAudit fills a Run's audit fields from one execution outcome: the
// status, redacted summaries, and a fixed error code and message for failures.
// Both the runtime and trigger paths use it so the stored shape stays the same.
func applyRunAudit(run *models.Run, input, out any, runErr error) {
	if runErr != nil {
		run.Status = models.RunFailed
		code, message := safeRunLogError(runErr)
		text := runErrorText(code, message)
		run.ErrorMessage = &text

		return
	}
	run.Status = models.RunSuccess
	if summary := summarizeForRunLog(input); summary != "" {
		run.InputSummary = &summary
	}
	if summary := summarizeForRunLog(out); summary != "" {
		run.OutputSummary = &summary
	}
}

// safeRunLogError maps an execution error to its fixed audit code and
// message. The original error text is never stored, so provider messages
// cannot leak credentials into a Run.
func safeRunLogError(err error) (code, message string) {
	if err == nil {
		return "", ""
	}
	var re *contract.RuntimeError
	if errors.As(err, &re) {
		code = re.Code
	}
	if code == "" {
		code = "internal_error"
	}
	if fixed, ok := safeRunLogMessages[code]; ok {
		return code, fixed
	}

	return code, "Action execution failed."
}

var safeRunLogMessages = map[string]string{
	"action_blocked":                "The action was blocked by runtime policy.",
	"authorization_failed":          "The provider rejected authorization.",
	"connection_not_found":          "The requested connection was not found.",
	"executor_unavailable":          "The action executor is unavailable.",
	"internal_error":                "The action failed unexpectedly.",
	"invalid_input":                 "The action input was invalid.",
	"oauth_refresh_unavailable":     "The OAuth credential could not be refreshed.",
	"oauth_token_expired":           "The OAuth credential has expired.",
	"oauth_token_refresh_failed":    "The OAuth credential could not be refreshed.",
	"oauth_reauth_required":         "The OAuth authorization requires reconnection.",
	"oauth_client_config_required":  "Configure an OAuth App before using this connection.",
	"connection_retired":            "The connection was retired.",
	"provider_error":                "The provider request failed.",
	"proxy_not_supported":           "The provider does not support proxy execution.",
	"proxy_response_too_large":      "The provider response exceeded the size limit.",
	"rate_limited":                  "The provider rate limit was reached.",
	"execution_cancelled":           "Action execution was cancelled; remote side effects may have completed.",
	"scope_missing":                 "The SaaS account is missing required scopes.",
	"credential_expired":            "The SaaS account requires reauthorization.",
	"insufficient_credit":           "Execution has insufficient credit.",
	"oauth_source_unavailable":      "SaaS execution is unavailable.",
	"oauth_source_unauthorized":     "The SaaS project key was rejected.",
	"oauth_source_forbidden":        "The SaaS project key is not allowed to perform this action.",
	"oauth_source_rate_limited":     "The SaaS execution rate limit was reached.",
	"oauth_source_provider_error":   "The SaaS provider request failed.",
	"mail_protocol_error":           "The mail provider request failed.",
	"connection_credential_invalid": "The connection credential was invalid.",
}

type runSummarizer struct {
	visited int
}

func (s *runSummarizer) value(v any, depth int, path string) any {
	if s.visited >= runSummaryMaxNodes || depth > runSummaryMaxDepth {
		return runSummaryTruncated
	}
	s.visited++
	if runSensitiveContext.MatchString(path) {
		return runSummaryRedacted
	}
	switch x := v.(type) {
	case nil, bool, float64:
		return x
	case string:
		return s.text(x, path)
	case []any:
		items := x
		if len(items) > runSummaryMaxArrayItems {
			items = items[:runSummaryMaxArrayItems]
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, s.value(item, depth+1, path))
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		count := 0
		for key, item := range x {
			if count >= runSummaryMaxObjectKeys {
				out["_truncated"] = true
				break
			}
			count++
			child := key
			if path != "" {
				child = path + "." + key
			}
			if runSensitiveKey.MatchString(key) {
				out[key] = runSummaryRedacted
				continue
			}
			out[key] = s.value(item, depth+1, child)
		}
		return out
	default:
		return runSummaryUnavailable
	}
}

func (s *runSummarizer) text(v string, path string) string {
	if runCredentialValue.MatchString(v) {
		return runSummaryRedacted
	}
	if runURLAuthority.MatchString(v) {
		return summarizeURL(v, path)
	}
	if len(v) > runSummaryMaxString {
		return v[:runSummaryMaxString] + runSummaryTruncated
	}

	return v
}

// summarizeURL keeps only the origin of a URL, and redacts URLs whose path
// or query names a temporary/credential-bearing resource.
func summarizeURL(v string, path string) string {
	u, err := url.Parse(v)
	if err != nil || u.Host == "" {
		if runSensitiveURL.MatchString(path) || hasSensitiveQuery(v) {
			return runSummaryRedactedURL
		}
		return v
	}
	if runSensitiveURL.MatchString(path) || u.User != nil || runSensitiveURL.MatchString(u.Path) || hasSensitiveQuery(v) {
		return runSummaryRedactedURL
	}
	if u.Scheme == "" {
		return "//" + u.Host
	}

	return u.Scheme + "://" + u.Host
}

func hasSensitiveQuery(v string) bool {
	visible := v
	if len(visible) > runSummaryMaxString {
		visible = visible[:runSummaryMaxString]
	}
	q := strings.Index(visible, "?")
	if q < 0 {
		return false
	}
	for _, pair := range strings.Split(visible[q+1:], "&") {
		name, _, _ := strings.Cut(pair, "=")
		if runSensitiveKey.MatchString(name) {
			return true
		}
	}

	return false
}

// runErrorText renders a failed Run's stored message as code: message.
func runErrorText(code, message string) string {
	if code == "" {
		return message
	}

	return fmt.Sprintf("%s: %s", code, message)
}
