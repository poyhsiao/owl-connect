package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"

	"app/models"
)

// ErrSaasNotConfigured reports that this deployment has no managed project, so
// connections stay self-hosted (ADR-0012).
var ErrSaasNotConfigured = errors.New("saas: no managed project configured")

// SaasError is a failure at the managed SaaS boundary. Code is stable and is
// recorded on Connection Requests and cleanup rows.
type SaasError struct {
	Code       string
	Message    string
	StatusCode int
	RetryAfter time.Duration
}

func (e *SaasError) Error() string {
	return fmt.Sprintf("saas %s: %s", e.Code, e.Message)
}

// SaasService owns the hosted OAuth flow and the cleanup of remote resources.
// The managed project and its key are deployment configuration; every
// Connection and Connection Request it touches is scoped to one Workspace.
type SaasService struct{}

// NewSaasService returns a SaasService.
func NewSaasService() *SaasService {
	return &SaasService{}
}

// Project returns the configured managed project, or ErrSaasNotConfigured.
func (s *SaasService) Project(ctx context.Context) (*models.ManagedProject, error) {
	project, err := model.Query[models.ManagedProject]().OrderBy("id").First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, ErrSaasNotConfigured
		}

		return nil, err
	}

	return &project, nil
}

// Source returns the hosted OAuth source for a service, or nil when the
// service is not hosted.
func (s *SaasService) Source(ctx context.Context, service string) (*models.OAuthSource, error) {
	source, err := model.Query[models.OAuthSource]().WhereEq("service", service).First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}

		return nil, err
	}

	return &source, nil
}

// ExternalUserID is this deployment's identity at the managed service. The
// instance identity is deployment-level data and is never returned to a
// Workspace.
func (s *SaasService) ExternalUserID(ctx context.Context) (string, error) {
	identity, err := model.Query[models.InstanceIdentity]().WhereEq("id", 1).First(ctx)
	if err == nil {
		return "open-connector:" + identity.InstanceID, nil
	}
	if !db.IsNotFound(err) {
		return "", err
	}
	identity = models.InstanceIdentity{ID: 1, InstanceID: uuid.NewString()}
	if err := model.Create(ctx, &identity); err != nil {
		if db.IsUniqueViolation(err) {
			existing, readErr := model.Query[models.InstanceIdentity]().WhereEq("id", 1).First(ctx)
			if readErr == nil {
				return "open-connector:" + existing.InstanceID, nil
			}
		}

		return "", err
	}

	return "open-connector:" + identity.InstanceID, nil
}

type saasEnvelope[T any] struct {
	Success bool `json:"success"`
	Data    T    `json:"data"`
}

type saasRemoteRequest struct {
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

type saasRemoteAccount struct {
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

type saasDeleteResult struct {
	ConnectedAccountID string `json:"connectedAccountId"`
	Deleted            bool   `json:"deleted"`
}

// saasCall sends one request to the managed project and decodes the data envelope.
// The project key is sent as a bearer token and never logged.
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

func (s *SaasService) CreateLink(ctx context.Context, project *models.ManagedProject, providerConfigID, externalUserID, alias, returnURI string) (*saasRemoteRequest, error) {
	remote, err := saasCall[saasRemoteRequest](ctx, project, http.MethodPost, "/connected-accounts/link", map[string]any{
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

func (s *SaasService) GetRemoteRequest(ctx context.Context, project *models.ManagedProject, remoteID string) (*saasRemoteRequest, error) {
	remote, err := saasCall[saasRemoteRequest](ctx, project, http.MethodGet, "/connection-requests/"+url.PathEscape(remoteID), nil)
	if err != nil {
		return nil, err
	}
	if remote.ProjectID != project.ProjectID || remote.ID != remoteID {
		return nil, &SaasError{Code: "oauth_source_mismatch", Message: "The SaaS authorization request identity does not match.", StatusCode: http.StatusConflict}
	}

	return &remote, nil
}

func (s *SaasService) GetRemoteAccount(ctx context.Context, project *models.ManagedProject, providerConfigID, externalUserID, accountID, service string) (*saasRemoteAccount, error) {
	query := url.Values{"providerConfigId": {providerConfigID}, "userId": {externalUserID}}
	account, err := saasCall[saasRemoteAccount](ctx, project, http.MethodGet, "/connected-accounts/"+url.PathEscape(accountID)+"?"+query.Encode(), nil)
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

func (s *SaasService) DeleteRemoteAccount(ctx context.Context, project *models.ManagedProject, providerConfigID, externalUserID, accountID string) error {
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

func completionURI(ctx context.Context, state string) string {
	origin := strings.TrimRight(config.From(ctx).App.URL, "/")

	return origin + "/oauth/saas/complete?request=" + url.QueryEscape(state)
}
