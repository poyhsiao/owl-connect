package services

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/httpclient"

	"app/models"
)

// SaasRemote is the single seam between this deployment and the managed SaaS
// project. The HTTP adapter is the production implementation; tests replace it
// with a fake so the hosted flows run without a network.
type SaasRemote interface {
	// CreateLink starts a remote connected-account link and returns the
	// authorization request the browser must open.
	CreateLink(ctx context.Context, project *models.ManagedProject, providerConfigID, externalUserID, alias, returnURI string) (*SaasRemoteRequest, error)
	// GetRequest reads one remote authorization request.
	GetRequest(ctx context.Context, project *models.ManagedProject, remoteID string) (*SaasRemoteRequest, error)
	// GetAccount reads one remote connected account.
	GetAccount(ctx context.Context, project *models.ManagedProject, providerConfigID, externalUserID, accountID, service string) (*SaasRemoteAccount, error)
	// DeleteAccount releases one remote connected account.
	DeleteAccount(ctx context.Context, project *models.ManagedProject, providerConfigID, externalUserID, accountID string) error
}

// SaasRemoteRequest is the remote side of a Connection Request.
type SaasRemoteRequest struct {
	ID                 string  `json:"id"`
	Status             string  `json:"status"`
	ProjectID          string  `json:"projectId"`
	ProviderConfigID   string  `json:"providerConfigId"`
	ExternalUserID     string  `json:"externalUserId"`
	Service            string  `json:"service"`
	Alias              *string `json:"alias"`
	AuthorizationURL   string  `json:"authorizationUrl"`
	ConnectedAccountID *string `json:"connectedAccountId"`
	ErrorCode          *string `json:"errorCode"`
	ErrorMessage       *string `json:"errorMessage"`
	ExpiresAt          string  `json:"expiresAt"`
}

// SaasRemoteAccount is a remote connected account.
type SaasRemoteAccount struct {
	ProjectID          string   `json:"projectId"`
	ProviderConfigID   string   `json:"providerConfigId"`
	Service            string   `json:"service"`
	ExternalUserID     string   `json:"externalUserId"`
	ConnectedAccountID string   `json:"connectedAccountId"`
	Alias              *string  `json:"alias"`
	Status             string   `json:"status"`
	ProviderAccountID  *string  `json:"providerAccountId"`
	AccountLabel       *string  `json:"accountLabel"`
	Scopes             []string `json:"scopes"`
}

// httpSaasRemote calls the managed project over HTTP. The project key is sent
// as a bearer token and never logged.
type httpSaasRemote struct{}

func (httpSaasRemote) CreateLink(ctx context.Context, project *models.ManagedProject, providerConfigID, externalUserID, alias, returnURI string) (*SaasRemoteRequest, error) {
	remote, err := saasCall[SaasRemoteRequest](ctx, project, http.MethodPost, "/connected-accounts/link", map[string]any{
		"providerConfigId": providerConfigID,
		"userId":           externalUserID,
		"alias":            alias,
		"returnUri":        returnURI,
	})
	if err != nil {
		return nil, err
	}
	if remote.ProjectID != project.ProjectID ||
		remote.ProviderConfigID != providerConfigID ||
		remote.ExternalUserID != externalUserID ||
		remote.Alias == nil || *remote.Alias != alias {
		return nil, &SaasError{Code: "oauth_source_mismatch", Message: "The SaaS authorization request identity does not match.", StatusCode: http.StatusConflict}
	}
	authorizationURL, err := url.Parse(remote.AuthorizationURL)
	base, baseErr := url.Parse(project.BaseURL)
	if err != nil || baseErr != nil || authorizationURL.Scheme != "https" || authorizationURL.Host != base.Host {
		return nil, &SaasError{Code: "oauth_source_protocol_error", Message: "The SaaS authorization URL must use the configured origin.", StatusCode: http.StatusBadGateway}
	}

	return &remote, nil
}

func (httpSaasRemote) GetRequest(ctx context.Context, project *models.ManagedProject, remoteID string) (*SaasRemoteRequest, error) {
	remote, err := saasCall[SaasRemoteRequest](ctx, project, http.MethodGet, "/connection-requests/"+url.PathEscape(remoteID), nil)
	if err != nil {
		return nil, err
	}
	if remote.ProjectID != project.ProjectID || remote.ID != remoteID {
		return nil, &SaasError{Code: "oauth_source_mismatch", Message: "The SaaS authorization request identity does not match.", StatusCode: http.StatusConflict}
	}

	return &remote, nil
}

func (httpSaasRemote) GetAccount(ctx context.Context, project *models.ManagedProject, providerConfigID, externalUserID, accountID, service string) (*SaasRemoteAccount, error) {
	query := url.Values{"providerConfigId": {providerConfigID}, "userId": {externalUserID}}
	account, err := saasCall[SaasRemoteAccount](ctx, project, http.MethodGet, "/connected-accounts/"+url.PathEscape(accountID)+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if account.ProjectID != project.ProjectID ||
		account.ProviderConfigID != providerConfigID ||
		account.ExternalUserID != externalUserID ||
		account.ConnectedAccountID != accountID ||
		account.Service != service {
		return nil, &SaasError{Code: "oauth_source_mismatch", Message: "The SaaS account does not match the requested identity.", StatusCode: http.StatusConflict}
	}

	return &account, nil
}

func (httpSaasRemote) DeleteAccount(ctx context.Context, project *models.ManagedProject, providerConfigID, externalUserID, accountID string) error {
	query := url.Values{"providerConfigId": {providerConfigID}, "userId": {externalUserID}}
	result, err := saasCall[saasDeleteResult](ctx, project, http.MethodDelete, "/connected-accounts/"+url.PathEscape(accountID)+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	if result.ConnectedAccountID != accountID || !result.Deleted {
		return &SaasError{Code: "oauth_source_mismatch", Message: "The SaaS deletion result identity does not match.", StatusCode: http.StatusConflict}
	}

	return nil
}

type saasEnvelope[T any] struct {
	Success bool `json:"success"`
	Data    T    `json:"data"`
}

type saasDeleteResult struct {
	ConnectedAccountID string `json:"connectedAccountId"`
	Deleted            bool   `json:"deleted"`
}

// saasCall sends one request to the managed project and decodes the data
// envelope.
func saasCall[T any](ctx context.Context, project *models.ManagedProject, method, path string, body any) (T, error) {
	var zero T

	client := httpclient.Token(project.ValuePlain()).AcceptJSON().Timeout(30 * time.Second)
	if body != nil {
		client = client.JSON(body)
	}
	response, err := client.Send(ctx, method, strings.TrimRight(project.BaseURL, "/")+"/v1/saas"+path)
	if err != nil {
		return zero, &SaasError{Code: "oauth_source_unavailable", Message: "The SaaS request could not be sent.", StatusCode: http.StatusBadGateway}
	}
	if err := saasStatusError(response); err != nil {
		return zero, err
	}
	envelope, err := response.JSON[saasEnvelope[T]]()
	if err != nil || !envelope.Success {
		return zero, &SaasError{Code: "oauth_source_protocol_error", Message: "The SaaS response does not match the expected contract.", StatusCode: http.StatusBadGateway}
	}

	return envelope.Data, nil
}

func saasStatusError(response *httpclient.Response) error {
	if response.Successful() {
		return nil
	}
	switch response.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &SaasError{Code: "oauth_source_unauthorized", Message: "The SaaS project key was rejected.", StatusCode: http.StatusServiceUnavailable}
	case http.StatusNotFound:
		return &SaasError{Code: "oauth_source_not_found", Message: "The SaaS resource was not found.", StatusCode: http.StatusNotFound}
	case http.StatusTooManyRequests:
		return &SaasError{Code: "oauth_source_rate_limited", Message: "The SaaS request was rate limited.", StatusCode: http.StatusTooManyRequests, RetryAfter: retryAfter(response)}
	default:
		return &SaasError{Code: "oauth_source_unavailable", Message: "The SaaS service is unavailable.", StatusCode: http.StatusBadGateway}
	}
}

func retryAfter(response *httpclient.Response) time.Duration {
	header := response.Header.Get("Retry-After")
	if header == "" {
		return 0
	}
	if seconds, err := time.ParseDuration(header + "s"); err == nil {
		return seconds
	}
	if at, err := http.ParseTime(header); err == nil {
		return time.Until(at)
	}

	return 0
}
