package services

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// SaasRequestInput starts a hosted OAuth authorization for one Workspace.
type SaasRequestInput struct {
	WorkspaceID int64
	Provider    string
	Name        string
	ReturnURI   *string
	TTL         time.Duration
}

// SaasRequestStart is the hosted request and the URL the browser must open.
type SaasRequestStart struct {
	Request          *models.ConnectionRequest
	AuthorizationURL string
}

// SaasPollResult is the request after one poll and, when it completed, the
// Connection it produced.
type SaasPollResult struct {
	Request    *models.ConnectionRequest
	Connection *models.Connection
}

// StartRequest begins a hosted OAuth authorization when the service has an
// OAuth source. It returns nil, nil when there is no managed project or no
// source, which keeps the caller on the self-hosted path.
func (s *SaasService) StartRequest(ctx context.Context, in SaasRequestInput) (*SaasRequestStart, error) {
	project, err := s.Project(ctx)
	if errors.Is(err, ErrSaasNotConfigured) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	source, err := s.Source(ctx, in.Provider)
	if err != nil {
		return nil, err
	}
	if source == nil {
		return nil, nil
	}
	if source.ManagedProjectID != project.ManagedProjectID {
		return nil, &SaasError{Code: "oauth_source_mismatch", Message: "The OAuth source no longer matches the managed project.", StatusCode: http.StatusConflict}
	}
	externalUserID, err := s.ExternalUserID(ctx)
	if err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = "default"
	}
	if in.TTL <= 0 {
		in.TTL = 10 * time.Minute
	}

	now := time.Now()
	leaseID := uuid.NewString()
	request := &models.ConnectionRequest{
		WorkspaceID:      in.WorkspaceID,
		Provider:         in.Provider,
		Name:             in.Name,
		Kind:             models.ConnectionRequestSaas,
		State:            uuid.NewString(),
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: &project.ManagedProjectID,
		ProviderConfigID: &source.ProviderConfigID,
		ExternalUserID:   &externalUserID,
		LeaseID:          &leaseID,
		LeaseUntil:       new(now.Add(45 * time.Second).UnixMilli()),
		SaasPhase:        new(models.SaasPhaseCreating),
		ReturnURI:        in.ReturnURI,
		ExpiresAt:        now.Add(in.TTL),
	}
	if err := requestTransitions.create(ctx, request); err != nil {
		return nil, err
	}

	remote, err := s.CreateLink(ctx, project, source.ProviderConfigID, externalUserID, "connect-"+request.State, completionURI(ctx, request.State))
	if err != nil {
		code, message := "oauth_source_result_unknown", "Authorization creation could not be confirmed. Check SaaS accounts before starting again."
		var saasErr *SaasError
		if errors.As(err, &saasErr) && (saasErr.Code == "oauth_source_mismatch" || saasErr.Code == "oauth_source_protocol_error") {
			code, message = saasErr.Code, saasErr.Message
		}
		if _, failErr := s.failRequest(ctx, request, leaseID, code, message); failErr != nil {
			return nil, failErr
		}

		return nil, &SaasError{Code: code, Message: message, StatusCode: http.StatusBadGateway}
	}

	expiresAt := request.ExpiresAt
	if parsed, parseErr := time.Parse(time.RFC3339, remote.ExpiresAt); parseErr == nil {
		expiresAt = parsed
	}
	advanced, err := requestTransitions.hostedCreated(ctx, request, leaseID, remote.ID, expiresAt, now.Add(2*time.Second))
	if err != nil {
		return nil, err
	}
	if !advanced {
		return nil, &SaasError{Code: "request_superseded", Message: "This authorization request was replaced or its lease was lost.", StatusCode: http.StatusConflict}
	}

	stored, err := s.request(ctx, in.WorkspaceID, request.State)
	if err != nil {
		return nil, err
	}

	return &SaasRequestStart{Request: stored, AuthorizationURL: remote.AuthorizationURL}, nil
}

// PollRequest advances one hosted request under a lease. It is a no-op when
// the request is not due or another poller holds the lease.
func (s *SaasService) PollRequest(ctx context.Context, workspaceID int64, state string) (*SaasPollResult, error) {
	request, err := s.request(ctx, workspaceID, state)
	if err != nil {
		return nil, err
	}
	result := &SaasPollResult{Request: request}
	if request.Status != models.ConnectionRequestInitiated || request.IsExpired() {
		return result, nil
	}

	now := time.Now()
	leaseID := uuid.NewString()
	claimed, err := requestTransitions.claimLease(ctx, request, workspaceID, leaseID, now)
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
func (s *SaasService) CompleteByState(ctx context.Context, state string) (*models.ConnectionRequest, error) {
	request, err := model.Query[models.ConnectionRequest]().
		WhereEq("state", state).
		WhereEq("kind", models.ConnectionRequestSaas).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, ErrConnectionRecordNotFound
		}

		return nil, err
	}
	if request.Status == models.ConnectionRequestInitiated {
		now := time.Now()
		if err := requestTransitions.makeDue(ctx, request.ID, now); err != nil {
			return nil, err
		}
		if _, err := s.PollRequest(ctx, request.WorkspaceID, state); err != nil {
			return nil, err
		}

		return s.request(ctx, request.WorkspaceID, state)
	}

	return &request, nil
}

// PollDue advances every hosted request whose poll schedule is due. Each
// request is polled inside its own Workspace.
func (s *SaasService) PollDue(ctx context.Context) error {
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

func (s *SaasService) advance(ctx context.Context, request *models.ConnectionRequest, leaseID string) (*SaasPollResult, error) {
	if request.SaasPhase != nil && *request.SaasPhase == models.SaasPhaseCreating {
		failed, err := s.failRequest(ctx, request, leaseID, "oauth_source_result_unknown", "Authorization creation could not be confirmed. Check SaaS accounts before starting again.")

		return &SaasPollResult{Request: failed}, err
	}
	if request.RemoteAccountID != nil && *request.RemoteAccountID != "" {
		connection, completed, err := s.completeRequest(ctx, request, leaseID, nil)

		return &SaasPollResult{Request: completed, Connection: connection}, err
	}

	project, err := s.Project(ctx)
	if errors.Is(err, ErrSaasNotConfigured) {
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_not_configured", "The managed project is no longer configured.")

		return &SaasPollResult{Request: failed}, failErr
	}
	if err != nil {
		return nil, err
	}
	if request.ManagedProjectID == nil || *request.ManagedProjectID != project.ManagedProjectID {
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_mismatch", "The OAuth project binding no longer matches.")

		return &SaasPollResult{Request: failed}, failErr
	}
	if request.RemoteRequestID == nil {
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_result_unknown", "The remote authorization request is missing.")

		return &SaasPollResult{Request: failed}, failErr
	}

	remote, err := s.GetRemoteRequest(ctx, project, *request.RemoteRequestID)
	if err != nil {
		return s.pollFailed(ctx, request, leaseID, err)
	}
	if remote.ProviderConfigID != ptrValue(request.ProviderConfigID) ||
		remote.ExternalUserID != ptrValue(request.ExternalUserID) ||
		remote.Service != request.Provider ||
		remote.Alias == nil || *remote.Alias != "connect-"+request.State {
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_mismatch", "The SaaS authorization result does not match the saved request.")

		return &SaasPollResult{Request: failed}, failErr
	}

	switch remote.Status {
	case "initiated":
		released, err := s.release(ctx, request, leaseID, time.Now().Add(2*time.Second), false)
		return &SaasPollResult{Request: released}, err
	case "connected":
		if remote.ConnectedAccountID == nil {
			failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_protocol_error", "The SaaS authorization is missing its connected account.")

			return &SaasPollResult{Request: failed}, failErr
		}
		account, err := s.GetRemoteAccount(ctx, project, ptrValue(request.ProviderConfigID), ptrValue(request.ExternalUserID), *remote.ConnectedAccountID, request.Provider)
		if err != nil {
			return s.pollFailed(ctx, request, leaseID, err)
		}
		if account.Alias == nil || *account.Alias != *remote.Alias {
			failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_source_mismatch", "The SaaS account alias does not match this authorization attempt.")

			return &SaasPollResult{Request: failed}, failErr
		}
		if account.Status != "active" && account.Status != "reauth_required" {
			failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_authorization_failed", "The SaaS account is not available.")

			return &SaasPollResult{Request: failed}, failErr
		}
		marked, err := requestTransitions.markCandidate(ctx, request, leaseID, account.ConnectedAccountID)
		if err != nil {
			return nil, err
		}
		if !marked {
			return &SaasPollResult{Request: request}, nil
		}
		connection, completed, err := s.completeRequest(ctx, request, leaseID, account.ProviderAccountID)

		return &SaasPollResult{Request: completed, Connection: connection}, err
	default:
		failed, failErr := s.failRequest(ctx, request, leaseID, "oauth_authorization_failed", "SaaS authorization failed or expired.")

		return &SaasPollResult{Request: failed}, failErr
	}
}

// pollFailed keeps transient failures pending with backoff; mismatches and
// protocol errors are terminal.
func (s *SaasService) pollFailed(ctx context.Context, request *models.ConnectionRequest, leaseID string, err error) (*SaasPollResult, error) {
	var saasErr *SaasError
	if errors.As(err, &saasErr) && (saasErr.Code == "oauth_source_mismatch" || saasErr.Code == "oauth_source_protocol_error") {
		failed, failErr := s.failRequest(ctx, request, leaseID, saasErr.Code, saasErr.Message)

		return &SaasPollResult{Request: failed}, failErr
	}

	delay := time.Duration(1<<min(request.PollAttempts, 4)) * 2 * time.Second
	if delay > 30*time.Second {
		delay = 30 * time.Second
	}
	if errors.As(err, &saasErr) && saasErr.RetryAfter > delay {
		delay = saasErr.RetryAfter
	}
	released, releaseErr := s.release(ctx, request, leaseID, time.Now().Add(delay), true)

	return &SaasPollResult{Request: released}, releaseErr
}

func (s *SaasService) request(ctx context.Context, workspaceID int64, state string) (*models.ConnectionRequest, error) {
	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspaceID)).
		WhereEq("state", state).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, ErrConnectionRecordNotFound
		}

		return nil, err
	}

	return &request, nil
}

func (s *SaasService) release(ctx context.Context, request *models.ConnectionRequest, leaseID string, next time.Time, failed bool) (*models.ConnectionRequest, error) {
	if _, err := requestTransitions.release(ctx, request, leaseID, next, failed); err != nil {
		return nil, err
	}

	return request, nil
}

func (s *SaasService) failRequest(ctx context.Context, request *models.ConnectionRequest, leaseID, code, message string) (*models.ConnectionRequest, error) {
	if _, err := requestTransitions.failHosted(ctx, request, leaseID, code, message); err != nil {
		return nil, err
	}

	return request, nil
}

// completeRequest turns a candidate request into a hosted Connection that
// holds only remote references. No credential is copied locally.
func (s *SaasService) completeRequest(ctx context.Context, request *models.ConnectionRequest, leaseID string, providerAccountID *string) (*models.Connection, *models.ConnectionRequest, error) {
	var connection *models.Connection
	err := db.Transaction(ctx, func(ctx context.Context) error {
		active, err := requestTransitions.extendLease(ctx, request, leaseID, time.Now().Add(45*time.Second))
		if err != nil {
			return err
		}
		if !active {
			return nil
		}

		existing, err := model.Query[models.Connection]().
			Scope(models.ConnectionForWorkspace(request.WorkspaceID)).
			WhereEq("provider", request.Provider).
			WhereEq("name", request.Name).
			First(ctx)
		switch {
		case err == nil:
			if existing.Status == models.ConnectionRetired {
				return ErrConnectionRetired
			}
			if existing.RemoteAccountID != nil &&
				(request.RemoteAccountID == nil || *existing.RemoteAccountID != *request.RemoteAccountID) {
				if err := queueAccountCleanup(ctx, &existing); err != nil {
					return err
				}
			}
			providerID := providerAccountID
			if providerID == nil {
				providerID = existing.ProviderAccountID
			}
			revision := existing.Revision + 1
			rows, err := model.Query[models.Connection]().
				WhereEq("id", existing.ID).
				WhereEq("revision", existing.Revision).
				Update(ctx, db.Values{
					"revision":            revision,
					"credentials":         nil,
					"source":              models.ConnectionSourceSaas,
					"managed_project_id":  request.ManagedProjectID,
					"provider_config_id":  request.ProviderConfigID,
					"external_user_id":    request.ExternalUserID,
					"remote_account_id":   request.RemoteAccountID,
					"local_request_id":    request.State,
					"provider_account_id": providerID,
				})
			if err != nil {
				return err
			}
			if rows != 1 {
				return ErrConnectionStaleRevision
			}
			refreshed, err := model.Query[models.Connection]().WhereEq("id", existing.ID).First(ctx)
			if err != nil {
				return err
			}
			connection = &refreshed
		case db.IsNotFound(err):
			created := &models.Connection{
				WorkspaceID:       request.WorkspaceID,
				Provider:          request.Provider,
				Name:              request.Name,
				AuthType:          models.AuthOAuth2,
				Status:            models.ConnectionActive,
				Revision:          1,
				Source:            models.ConnectionSourceSaas,
				ManagedProjectID:  request.ManagedProjectID,
				ProviderConfigID:  request.ProviderConfigID,
				ExternalUserID:    request.ExternalUserID,
				RemoteAccountID:   request.RemoteAccountID,
				LocalRequestID:    &request.State,
				ProviderAccountID: providerAccountID,
			}
			if err := model.Create(ctx, created); err != nil {
				return err
			}
			connection = created
		default:
			return err
		}

		completed, err := requestTransitions.completeHosted(ctx, request, leaseID, connection.ID, connection.Revision)
		if err != nil {
			return err
		}
		if !completed {
			return ErrConnectionRequestSettled
		}

		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return connection, request, nil
}

// queueRequestCleanup records the remote resources of a request that will
// never finish, so the cleanup job can release them. Every path that settles a
// hosted request uses this one statement.
func queueRequestCleanup(ctx context.Context, request *models.ConnectionRequest) error {
	status := models.SaasCleanupManual
	if request.RemoteRequestID != nil || request.RemoteAccountID != nil {
		status = models.SaasCleanupPending
	}
	_, err := db.Exec(ctx, `insert into saas_cleanup
		(id, managed_project_id, provider_config_id, external_user_id, remote_request_id, remote_account_id, status, created_at, service, request_expires_at)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict (id) do nothing`,
		"request:"+request.State,
		ptrValue(request.ManagedProjectID),
		ptrValue(request.ProviderConfigID),
		ptrValue(request.ExternalUserID),
		request.RemoteRequestID,
		request.RemoteAccountID,
		status,
		time.Now().UnixMilli(),
		request.Provider,
		request.ExpiresAt.UTC().Format(time.RFC3339),
	)

	return err
}

// queueAccountCleanup records a remote account that no local Connection
// references any more. The cleanup job releases it; the id matches the
// reference's account:<managed project>:<remote account> key.
func queueAccountCleanup(ctx context.Context, connection *models.Connection) error {
	if connection == nil || connection.Source != models.ConnectionSourceSaas ||
		connection.ManagedProjectID == nil || connection.RemoteAccountID == nil ||
		*connection.RemoteAccountID == "" {
		return nil
	}
	_, err := db.Exec(ctx, `insert into saas_cleanup
		(id, managed_project_id, provider_config_id, external_user_id, remote_account_id, created_at, service)
		values (?, ?, ?, ?, ?, ?, ?)
		on conflict (id) do nothing`,
		"account:"+*connection.ManagedProjectID+":"+*connection.RemoteAccountID,
		*connection.ManagedProjectID,
		ptrValue(connection.ProviderConfigID),
		ptrValue(connection.ExternalUserID),
		*connection.RemoteAccountID,
		time.Now().UnixMilli(),
		connection.Provider,
	)

	return err
}

func ptrValue[T any](value *T) T {
	if value == nil {
		var zero T

		return zero
	}

	return *value
}
