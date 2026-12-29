package comms

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	mxToolboxLookupBaseURL  = "https://mxtoolbox.com"
	mxToolboxAccountBaseURL = "https://api.mxtoolbox.com"
)

var mxToolboxLookups = map[string]struct {
	command, inputKey string
}{
	"mx_toolbox.lookup_bimi_record":    {"bimi", "domain"},
	"mx_toolbox.lookup_blacklist":      {"blacklist", "domain_or_ip"},
	"mx_toolbox.lookup_dkim":           {"dkim", "domain"},
	"mx_toolbox.lookup_dmarc":          {"dmarc", "domain"},
	"mx_toolbox.lookup_dns":            {"dns", "domain"},
	"mx_toolbox.lookup_http":           {"http", "domain"},
	"mx_toolbox.lookup_mta_sts_record": {"mta-sts", "domain"},
	"mx_toolbox.lookup_mx":             {"mx", "domain"},
	"mx_toolbox.lookup_ping":           {"ping", "domain_or_ip"},
	"mx_toolbox.lookup_smtp":           {"smtp", "domain"},
	"mx_toolbox.lookup_spf":            {"spf", "domain"},
}

type mxToolboxExecutor struct {
	client         *http.Client
	lookupBaseURL  string
	accountBaseURL string
}

func NewMxToolboxExecutor() *mxToolboxExecutor {
	return &mxToolboxExecutor{
		client:         http.DefaultClient,
		lookupBaseURL:  mxToolboxLookupBaseURL,
		accountBaseURL: mxToolboxAccountBaseURL,
	}
}

func (e *mxToolboxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MxToolbox", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	target := ""
	switch req.ActionID {
	case "mx_toolbox.usage_check":
		target = e.accountBaseURL + "/api/v1/Usage"
	case "mx_toolbox.monitor_status":
		target = e.accountBaseURL + "/api/v1/monitor"
	default:
		lookup, ok := mxToolboxLookups[req.ActionID]
		if !ok {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
		argument, err := providers.ProviderInputString(req.Input, lookup.inputKey)
		if err != nil {
			return nil, err
		}
		target = e.lookupBaseURL + "/api/v1/lookup/" + providers.JSEncode(lookup.command) + "/" + providers.JSEncode(argument)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := mxToolboxErrorMessage(payload, raw, status)
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	return payload, nil
}

func mxToolboxErrorMessage(payload any, raw []byte, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "Message", "error", "Error"} {
			if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
				return value
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}
	return "MxToolbox request failed with status " + strconv.Itoa(status)
}
