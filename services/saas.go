package services

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/config"
	"go.laravel.com/db"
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
type SaasService struct {
	// Remote is the managed SaaS boundary. A nil Remote uses the HTTP adapter.
	Remote SaasRemote
}

// NewSaasService returns a SaasService that talks to the managed project over
// HTTP.
func NewSaasService() *SaasService {
	return &SaasService{Remote: httpSaasRemote{}}
}

func (s *SaasService) remote() SaasRemote {
	if s.Remote == nil {
		return httpSaasRemote{}
	}

	return s.Remote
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

func completionURI(ctx context.Context, state string) string {
	origin := strings.TrimRight(config.From(ctx).App.URL, "/")

	return origin + "/oauth/saas/complete?request=" + url.QueryEscape(state)
}
