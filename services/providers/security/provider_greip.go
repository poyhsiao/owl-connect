package security

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net"
	"net/http"
	"strings"
)

const greipAPIBaseURL = "https://greipapi.com"

type greipExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGreipExecutor() *greipExecutor {
	return &greipExecutor{client: http.DefaultClient, baseURL: greipAPIBaseURL}
}

var greipActionSpecs = map[string]providers.ActionSpec{
	"greip.lookup_asn":     {Method: http.MethodGet, Path: "/lookup/asn", Query: []providers.ActionField{{Name: "asn", Input: "asn", Required: true}, {Name: "mode", Input: "mode", Enum: []string{"live", "test"}}}},
	"greip.lookup_country": {Method: http.MethodGet, Path: "/lookup/country", Query: []providers.ActionField{{Name: "CountryCode", Input: "CountryCode", Required: true}, {Name: "params", Input: "params", Kind: providers.ActionCSV}, {Name: "lang", Input: "lang", Enum: []string{"EN", "AR", "DE", "FR", "ES", "JA", "ZH", "RU"}}, {Name: "mode", Input: "mode", Enum: []string{"live", "test"}}, {Name: "userID", Input: "userID"}}},
	"greip.lookup_ip":      {Method: http.MethodGet, Path: "/lookup/ip", Query: []providers.ActionField{{Name: "ip", Input: "ip", Required: true}, {Name: "params", Input: "params", Kind: providers.ActionCSV}, {Name: "lang", Input: "lang", Enum: []string{"EN", "AR", "DE", "FR", "ES", "JA", "ZH", "RU"}}, {Name: "mode", Input: "mode", Enum: []string{"live", "test"}}, {Name: "userID", Input: "userID"}}},
}

func (e *greipExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := greipActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Greip", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if req.ActionID == "greip.lookup_ip" {
		ip, err := providers.ProviderInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		if net.ParseIP(ip) == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ip must be an IPv4 or IPv6 address.")
		}
	}
	if req.ActionID == "greip.lookup_country" {
		if code := providers.ProviderOptionalString(req.Input, "CountryCode"); code != "" {
			req.Input["CountryCode"] = strings.ToUpper(code)
		}
	}
	specCopy := spec
	specCopy.Query = append(specCopy.Query, providers.ActionField{Name: "format", Kind: providers.ActionConst, Const: "JSON"})
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, specCopy, req.Input,
		map[string]string{auth.HeaderName: auth.HeaderValue}, secret)

}
