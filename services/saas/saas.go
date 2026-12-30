package saas

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/catalog"
)

// ErrSaasNotConfigured reports that this deployment has no managed project, so
// connections stay self-hosted (ADR-0012).
var ErrSaasNotConfigured = errors.New("saas: no managed project configured")

// Error is a failure at the managed SaaS boundary. Code is stable and is
// recorded on Connection Requests and cleanup rows.
type Error struct {
	Code              string
	Message           string
	StatusCode        int
	RetryAfter        time.Duration
	RetryAfterHeader  string
	Reason            string
	FailureKind       string
	RemoteExecutionID string
}

func (e *Error) Error() string {
	return fmt.Sprintf("saas %s: %s", e.Code, e.Message)
}

// Service owns the hosted OAuth flow and the cleanup of remote resources.
// The managed project and its key are deployment configuration; every
// Connection and Connection Request it touches is scoped to one Workspace.
type Service struct {
	// Remote is the managed OAuth boundary. A nil Remote uses the HTTP adapter.
	Remote Remote
	// Client is the discovery and execution boundary. A nil Client uses the
	// HTTP adapter.
	Client Client
	// Catalog resolves provider capabilities for source selection and
	// execution validation.
	Catalog *catalog.Catalog
}

// NewSaasService returns a Service that talks to the managed project over
// HTTP.
func NewSaasService(catalogs ...*catalog.Catalog) *Service {
	service := &Service{Remote: httpSaasRemote{}}
	if len(catalogs) > 0 {
		service.Catalog = catalogs[0]
	}

	return service
}

func (s *Service) remote() Remote {
	if s.Remote == nil {
		return httpSaasRemote{}
	}

	return s.Remote
}

// Project returns the configured managed project, or ErrSaasNotConfigured.
func (s *Service) Project(ctx context.Context) (*models.ManagedProject, error) {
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
func (s *Service) Source(ctx context.Context, service string) (*models.OAuthSource, error) {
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
func (s *Service) ExternalUserID(ctx context.Context) (string, error) {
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

func (s *Service) completionURI(ctx context.Context, state string) (string, error) {
	origin, err := s.requireOrigin(ctx)
	if err != nil {
		return "", err
	}

	return origin + "/oauth/saas/complete?request=" + url.QueryEscape(state), nil
}

// ExpectedRedirectURI returns the local completion callback origin used by the
// hosted OAuth flow.
func (s *Service) ExpectedRedirectURI(ctx context.Context) (string, error) {
	origin, err := s.requireOrigin(ctx)
	if err != nil {
		return "", err
	}

	return origin + "/oauth/saas/complete", nil
}
