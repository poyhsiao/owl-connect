package saas

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/connections"
)

// RequestInput starts a hosted OAuth authorization for one Workspace.
type RequestInput struct {
	WorkspaceID int64
	Provider    string
	Name        string
	ReturnURI   *string
	TTL         time.Duration
}

// RequestStart is the hosted request and the URL the browser must open.
type RequestStart struct {
	Request          *models.ConnectionRequest
	AuthorizationURL string
}

// PollResult is the request after one poll and, when it completed, the
// Connection it produced.
type PollResult struct {
	Request    *models.ConnectionRequest
	Connection *models.Connection
}

// StartRequest begins a hosted OAuth authorization when the service has an
// OAuth source. It returns nil, nil when there is no managed project or no
// source, which keeps the caller on the self-hosted path.
func (s *Service) StartRequest(ctx context.Context, in RequestInput) (*RequestStart, error) {
	if in.Name == "" {
		in.Name = "default"
	}
	if in.TTL <= 0 {
		in.TTL = 10 * time.Minute
	}

	var project *models.ManagedProject
	var source *models.OAuthSource
	var externalUserID string
	var request *models.ConnectionRequest
	var callbackURI string
	state := uuid.NewString()
	leaseID := uuid.NewString()
	now := time.Now()
	err := db.Transaction(ctx, func(ctx context.Context) error {
		storedProject, err := model.Query[models.ManagedProject]().OrderBy("id").LockForUpdate().First(ctx)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		storedSource, err := model.Query[models.OAuthSource]().WhereEq("service", in.Provider).First(ctx)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if storedSource.ManagedProjectID != storedProject.ManagedProjectID {
			return &Error{Code: "oauth_source_mismatch", Message: "The OAuth source no longer matches the managed project.", StatusCode: http.StatusConflict}
		}
		callbackURI, err = s.completionURI(ctx, state)
		if err != nil {
			return err
		}
		userID, err := s.ExternalUserID(ctx)
		if err != nil {
			return err
		}
		now = time.Now()
		created := &models.ConnectionRequest{
			WorkspaceID:      in.WorkspaceID,
			Provider:         in.Provider,
			Name:             in.Name,
			Kind:             models.ConnectionRequestSaas,
			State:            state,
			Status:           models.ConnectionRequestInitiated,
			ManagedProjectID: &storedProject.ManagedProjectID,
			ProviderConfigID: &storedSource.ProviderConfigID,
			ExternalUserID:   &userID,
			LeaseID:          &leaseID,
			LeaseUntil:       new(now.Add(45 * time.Second).UnixMilli()),
			SaasPhase:        new(models.SaasPhaseCreating),
			ReturnURI:        in.ReturnURI,
			ExpiresAt:        now.Add(in.TTL),
		}
		if err := connections.NewHostedFlow().Start(ctx, created); err != nil {
			return err
		}
		project, source, externalUserID, request = &storedProject, &storedSource, userID, created
		return nil
	})
	if err != nil {
		return nil, err
	}
	if request == nil {
		return nil, nil
	}

	remote, err := s.remote().CreateLink(ctx, project, source.ProviderConfigID, externalUserID, "connect-"+request.State, callbackURI)
	if err != nil {
		code, message := "oauth_source_result_unknown", "Authorization creation could not be confirmed. Check SaaS accounts before starting again."
		var saasErr *Error
		if errors.As(err, &saasErr) && (saasErr.Code == "oauth_source_mismatch" || saasErr.Code == "oauth_source_protocol_error") {
			code, message = saasErr.Code, saasErr.Message
		}
		if _, failErr := s.failRequest(ctx, request, leaseID, code, message); failErr != nil {
			return nil, failErr
		}

		return nil, &Error{Code: code, Message: message, StatusCode: http.StatusBadGateway}
	}

	expiresAt := request.ExpiresAt
	if parsed, parseErr := time.Parse(time.RFC3339, remote.ExpiresAt); parseErr == nil {
		expiresAt = parsed
	}
	advanced, err := connections.NewHostedFlow().LinkCreated(ctx, request, leaseID, remote.ID, expiresAt, now.Add(2*time.Second))
	if err != nil {
		return nil, err
	}
	if !advanced {
		return nil, &Error{Code: "request_superseded", Message: "This authorization request was replaced or its lease was lost.", StatusCode: http.StatusConflict}
	}

	stored, err := s.request(ctx, in.WorkspaceID, request.State)
	if err != nil {
		return nil, err
	}

	return &RequestStart{Request: stored, AuthorizationURL: remote.AuthorizationURL}, nil
}

// PollRequest advances one hosted request under a lease. It is a no-op when
// the request is not due or another poller holds the lease.
func (s *Service) PollRequest(ctx context.Context, workspaceID int64, state string) (*PollResult, error) {
	request, err := s.request(ctx, workspaceID, state)
	if err != nil {
		return nil, err
	}
	result := &PollResult{Request: request}
	if request.Status != models.ConnectionRequestInitiated || request.IsExpired() {
		return result, nil
	}

	now := time.Now()
	leaseID := uuid.NewString()
	claimed, err := connections.NewHostedFlow().Claim(ctx, request, workspaceID, leaseID, now)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return result, nil
	}

	request, err = s.request(ctx, workspaceID, state)
	if err != nil {
		return nil, err
	}

	return s.advance(ctx, request, leaseID)
}

// CompleteByState advances a hosted request from the public completion
// callback. The state is the only handle the browser carries back, so the
// request is looked up by state and polled inside its own Workspace. It is
// safe to call repeatedly: a settled request is returned unchanged and a lease
// held by another poller makes the poll a no-op.
func (s *Service) CompleteByState(ctx context.Context, state string) (*models.ConnectionRequest, error) {
	request, err := connections.NewHostedFlow().Find(ctx, state)
	if err != nil {
		return nil, err
	}
	if request.Kind != models.ConnectionRequestSaas {
		return nil, connections.ErrConnectionRecordNotFound
	}
	if request.Status == models.ConnectionRequestInitiated {
		now := time.Now()
		if err := connections.NewHostedFlow().MakeDue(ctx, request.ID, now); err != nil {
			return nil, err
		}
		if _, err := s.PollRequest(ctx, request.WorkspaceID, state); err != nil {
			return nil, err
		}

		return s.request(ctx, request.WorkspaceID, state)
	}

	return request, nil
}

// PollDue advances every hosted request whose poll schedule is due. Each
// request is polled inside its own Workspace.
func (s *Service) PollDue(ctx context.Context) error {
	now := time.Now()
	requests, err := model.Query[models.ConnectionRequest]().
		WhereEq("kind", models.ConnectionRequestSaas).
		WhereEq("status", models.ConnectionRequestInitiated).
		Where("expires_at", ">", now).
		Where("next_poll_at", "<=", now.UnixMilli()).
		WhereRaw("(lease_until is null or lease_until <= ?)", now.UnixMilli()).
		OrderBy("id").
		Limit(50).
		Get(ctx)
	if err != nil {
		return err
	}

	var firstErr error
	for i := range requests {
		if _, err := s.PollRequest(ctx, requests[i].WorkspaceID, requests[i].State); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	return firstErr
}

func (s *Service) advance(ctx context.Context, request *models.ConnectionRequest, leaseID string) (*PollResult, error) {
	if request.SaasPhase != nil && *request.SaasPhase == models.SaasPhaseCreating {
		failed, err := s.failRequest(ctx, request, leaseID, "oauth_source_result_unknown", "Authorization creation could not be confirmed. Check SaaS accounts before starting again.")

		return &PollResult{Request: failed}, err
	}
	if request.RemoteAccountID != nil && *request.RemoteAccountID != "" {
		connection, completed, err := s.completeRequest(ctx, request, leaseID, nil)

		return &PollResult{Request: completed, Connection: connection}, err
	}

	project, err := s.Project(ctx)
	if errors.Is(err, ErrSaasNotConfigured) {
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_not_configured", "The managed project is no longer configured.")

		return &PollResult{Request: failed}, failErr
	}
	if err != nil {
		return nil, err
	}
	if request.ManagedProjectID == nil || *request.ManagedProjectID != project.ManagedProjectID {
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_mismatch", "The OAuth project binding no longer matches.")

		return &PollResult{Request: failed}, failErr
	}
	if request.RemoteRequestID == nil {
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_result_unknown", "The remote authorization request is missing.")

		return &PollResult{Request: failed}, failErr
	}

	remote, err := s.remote().GetRequest(ctx, project, *request.RemoteRequestID)
	if err != nil {
		return s.pollFailed(ctx, request, leaseID, err)
	}
	if remote.ProviderConfigID != ptrValue(request.ProviderConfigID) ||
		remote.ExternalUserID != ptrValue(request.ExternalUserID) ||
		remote.Service != request.Provider ||
		remote.Alias == nil || *remote.Alias != "connect-"+request.State {
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_mismatch", "The SaaS authorization result does not match the saved request.")

		return &PollResult{Request: failed}, failErr
	}

	switch remote.Status {
	case "initiated":
		released, err := s.release(ctx, request, leaseID, time.Now().Add(2*time.Second), false)
		return &PollResult{Request: released}, err
	case "connected":
		if remote.ConnectedAccountID == nil {
			failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_protocol_error", "The SaaS authorization is missing its connected account.")

			return &PollResult{Request: failed}, failErr
		}
		account, err := s.remote().GetAccount(ctx, project, ptrValue(request.ProviderConfigID), ptrValue(request.ExternalUserID), *remote.ConnectedAccountID, request.Provider)
		if err != nil {
			return s.pollFailed(ctx, request, leaseID, err)
		}
		if account.Alias == nil || *account.Alias != *remote.Alias {
			failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_mismatch", "The SaaS account alias does not match this authorization attempt.")

			return &PollResult{Request: failed}, failErr
		}
		if account.Status != "active" && account.Status != "reauth_required" {
			failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_authorization_failed", "The SaaS account is not available.")

			return &PollResult{Request: failed}, failErr
		}
		marked, err := connections.NewHostedFlow().MarkCandidate(ctx, request, leaseID, account.ConnectedAccountID)
		if err != nil {
			return nil, err
		}
		if !marked {
			return &PollResult{Request: request}, nil
		}
		connection, completed, err := s.completeRequest(ctx, request, leaseID, account.ProviderAccountID)

		return &PollResult{Request: completed, Connection: connection}, err
	default:
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_authorization_failed", "SaaS authorization failed or expired.")

		return &PollResult{Request: failed}, failErr
	}
}

// pollFailed keeps transient failures pending with backoff; mismatches and
// protocol errors are terminal.
func (s *Service) pollFailed(ctx context.Context, request *models.ConnectionRequest, leaseID string, err error) (*PollResult, error) {
	var saasErr *Error
	if errors.As(err, &saasErr) && (saasErr.Code == "oauth_source_mismatch" || saasErr.Code == "oauth_source_protocol_error") {
		failed, failErr := s.failRequest(ctx, request, leaseID, saasErr.Code, saasErr.Message)

		return &PollResult{Request: failed}, failErr
	}

	delay := time.Duration(1<<min(request.PollAttempts, 4)) * 2 * time.Second
	if delay > 30*time.Second {
		delay = 30 * time.Second
	}
	if errors.As(err, &saasErr) && saasErr.RetryAfter > delay {
		delay = saasErr.RetryAfter
	}
	released, releaseErr := s.release(ctx, request, leaseID, time.Now().Add(delay), true)

	return &PollResult{Request: released}, releaseErr
}

func (s *Service) request(ctx context.Context, workspaceID int64, state string) (*models.ConnectionRequest, error) {
	return connections.NewHostedFlow().FindInWorkspace(ctx, workspaceID, state)
}

func (s *Service) release(ctx context.Context, request *models.ConnectionRequest, leaseID string, next time.Time, failed bool) (*models.ConnectionRequest, error) {
	if _, err := connections.NewHostedFlow().Release(ctx, request, leaseID, next, failed); err != nil {
		return nil, err
	}

	return request, nil
}

func (s *Service) failRequest(ctx context.Context, request *models.ConnectionRequest, leaseID, code, message string) (*models.ConnectionRequest, error) {
	if _, err := connections.NewHostedFlow().Fail(ctx, request, leaseID, code, message); err != nil {
		return nil, err
	}

	return request, nil
}

// completeRequest turns a candidate request into a hosted Connection that
// holds only remote references. No credential is copied locally.
func (s *Service) completeRequest(ctx context.Context, request *models.ConnectionRequest, leaseID string, providerAccountID *string) (*models.Connection, *models.ConnectionRequest, error) {
	connection, err := connections.NewHostedFlow().Complete(ctx, request, leaseID, providerAccountID)
	if err != nil {
		return nil, nil, err
	}

	return connection, request, nil
}

func ptrValue[T any](value *T) T {
	if value == nil {
		var zero T

		return zero
	}

	return *value
}
