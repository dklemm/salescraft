package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Lifetimes of sessions and one-time links (docs/SPEC.md §4.5).
const (
	// SessionLifetime is how long a session lives after it was last seen (sliding).
	SessionLifetime = 30 * 24 * time.Hour
	// ProviderSessionLifetime is how long a session made with the workspace's provider lives, however
	// it is used (docs/SPEC.md R-4.5.29): someone removed at the provider loses access within a day.
	ProviderSessionLifetime = 24 * time.Hour
	// InviteLifetime is how long an invite can be accepted.
	InviteLifetime = 7 * 24 * time.Hour
	// ResetLifetime is how long a password-reset link works.
	ResetLifetime = time.Hour
	// SetPasswordLifetime is how long the first owner's set-password link works.
	SetPasswordLifetime = 7 * 24 * time.Hour
	// touchInterval is how often a session's last_seen is written: at most once per interval, so a busy
	// session does not write on every request. Its expiry slides by the same steps.
	touchInterval = 5 * time.Minute
)

// The expected outcomes of sign-in (docs/SPEC.md §5.3).
var (
	// ErrInvalidCredentials: the email or the password is wrong, or the user is no member of this
	// workspace. One answer for all three, so it tells nobody which emails have accounts.
	ErrInvalidCredentials = &command.Error{Kind: command.KindUnauthenticated, Code: "invalid_credentials", Detail: "the email or password is wrong"}
	// ErrCSRF: a cookie-authenticated write without the session's CSRF token.
	ErrCSRF = &command.Error{Kind: command.KindForbidden, Code: "csrf_token_invalid", Detail: "send the X-CSRF-Token header with the token you got when you signed in"}
	// ErrTooManyAttempts: the sign-in limits per client address or per email were reached.
	ErrTooManyAttempts = &command.Error{Kind: command.KindRateLimited, Code: "too_many_attempts", Detail: "too many sign-in attempts; wait a few minutes and try again"}
	// ErrHashingBusy: every password-hashing slot of the server stayed taken. The same kind and code as
	// ErrTooManyAttempts (errors.Is matches both), with a detail that asks for a retry in a moment.
	ErrHashingBusy = &command.Error{Kind: command.KindRateLimited, Code: "too_many_attempts", Detail: "the server is busy checking passwords; try again in a moment"}
	// ErrInviteNotFound: no invite of this workspace has this token.
	ErrInviteNotFound = command.NotFound("invite_not_found", "this invitation link is not valid here")
	// ErrInviteExpired, ErrInviteAccepted, ErrInviteRevoked: the invite cannot be accepted any more.
	ErrInviteExpired  = &command.Error{Kind: command.KindConflict, Code: "invite_expired", Detail: "this invitation has expired: ask for a new one"}
	ErrInviteAccepted = &command.Error{Kind: command.KindConflict, Code: "invite_accepted", Detail: "this invitation has been accepted already: sign in instead"}
	ErrInviteRevoked  = &command.Error{Kind: command.KindConflict, Code: "invite_revoked", Detail: "this invitation was withdrawn"}
	// ErrPasswordLinkInvalid: the reset or set-password link is unknown here, used or expired.
	ErrPasswordLinkInvalid = command.NotFound("password_link_invalid", "this link is not valid: it was used already, has expired or belongs elsewhere; ask for a new one")
)

// Config is what the service needs.
type Config struct {
	Store   *store.Store
	Origins Origins
	Mailer  Mailer
	// SessionKey signs the CSRF tokens (CRM_SESSION_KEY).
	SessionKey []byte
	// Logger reports real failures only (an email that could not be sent in the background).
	Logger         *slog.Logger
	TracerProvider trace.TracerProvider
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// MaxConcurrentHashes bounds the argon2id hashes (19 MiB each) the process computes at once;
	// 2 × GOMAXPROCS when 0.
	MaxConcurrentHashes int
	// HashWait is how long a sign-in waits for a free hashing slot before it is refused with
	// ErrTooManyAttempts; DefaultHashWait when 0.
	HashWait time.Duration
}

// DefaultHashWait is how long a sign-in waits for a free hashing slot by default.
const DefaultHashWait = 2 * time.Second

// Service is sign-in: sessions, invites and password links.
type Service struct {
	cfg     Config
	now     func() time.Time
	cookies Cookies
	layer   *command.Layer

	loginIP, loginEmail, resetIP, resetEmail *limiter

	// hashSlots holds one token per argon2id hash running: a burst of sign-ins, spread over many
	// client addresses, cannot allocate more than cap(hashSlots) × 19 MiB at once.
	hashSlots chan struct{}
	hashWait  time.Duration

	background sync.WaitGroup
}

// New is the service. Its own commands (sign in and out, accept an invite, the password links) run
// through a command layer of their own, which no adapter exposes; invite.create and invite.revoke are
// in Commands, for the server's registry.
func New(cfg *Config) *Service {
	s := &Service{cfg: *cfg, now: cfg.Now, cookies: Cookies{Secure: cfg.Origins.Secure()}}
	if s.now == nil {
		s.now = time.Now
	}
	if s.cfg.TracerProvider == nil {
		s.cfg.TracerProvider = noop.NewTracerProvider()
	}
	if s.cfg.Logger == nil {
		s.cfg.Logger = slog.New(slog.DiscardHandler)
	}
	slots := cfg.MaxConcurrentHashes
	if slots <= 0 {
		slots = 2 * runtime.GOMAXPROCS(0)
	}
	s.hashSlots = make(chan struct{}, slots)
	s.hashWait = cfg.HashWait
	if s.hashWait <= 0 {
		s.hashWait = DefaultHashWait
	}
	s.loginIP, s.loginEmail = newLimiter(LoginPerIP, s.now), newLimiter(LoginPerEmail, s.now)
	s.resetIP, s.resetEmail = newLimiter(ResetPerIP, s.now), newLimiter(ResetPerEmail, s.now)
	s.layer = command.NewLayer(cfg.Store, command.MustRegistry(s.ownCommands()...),
		command.WithClock(s.now), command.WithTracerProvider(s.cfg.TracerProvider))
	return s
}

// Commands are the auth commands adapters expose (invite.create, invite.revoke, user.set_locale). s
// may be nil where only their definitions are needed (the OpenAPI document).
func Commands(s *Service) []command.Command {
	return []command.Command{inviteCreate(s), inviteRevoke(s), userSetLocale}
}

// ownCommands are the commands only the service runs, each as the person signing in.
func (s *Service) ownCommands() []command.Command {
	return []command.Command{s.sessionCreate(), s.sessionRevoke(), s.inviteAccept(), s.resetRequest(), s.passwordSet(), s.identityLink()}
}

// Cookies are the service's cookies: Secure where the workspaces are served over HTTPS.
func (s *Service) Cookies() Cookies { return s.cookies }

// Wait waits for the emails sent in the background (password-reset requests) to be sent.
func (s *Service) Wait() { s.background.Wait() }

// WaitContext is Wait until ctx ends: true when every email sent in the background was sent (or
// failed and was logged), false when ctx ended first and some are still being sent.
func (s *Service) WaitContext(ctx context.Context) bool {
	done := make(chan struct{})
	go func() {
		s.background.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// ResolveWorkspace returns the workspace a request's Host header names (Origins.Slug), looked up in
// the workspace directory; workspace.ErrWorkspaceNotFound when there is none.
func (s *Service) ResolveWorkspace(ctx context.Context, host string) (uuid.UUID, error) {
	slug, ok := s.cfg.Origins.Slug(host)
	if !ok {
		return uuid.Nil, workspace.ErrWorkspaceNotFound
	}
	var id uuid.UUID
	err := s.cfg.Store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		if id, err = q.GetWorkspaceIDBySlug(ctx, slug); err != nil {
			return fmt.Errorf("look up the slug: %w", err)
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, workspace.ErrWorkspaceNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("auth: resolve workspace %q: %w", slug, err)
	}
	return id, nil
}

// hashSlot waits up to hashWait for one of the process's hashing slots and returns its release. When
// none frees up in time, or the request ends first, the request is refused with ErrHashingBusy
// rather than queued without limit.
func (s *Service) hashSlot(ctx context.Context) (release func(), err error) {
	timer := time.NewTimer(s.hashWait)
	defer timer.Stop()
	select {
	case s.hashSlots <- struct{}{}:
		return func() { <-s.hashSlots }, nil
	case <-timer.C:
		return nil, ErrHashingBusy
	case <-ctx.Done():
		return nil, ErrHashingBusy
	}
}

// hashPassword is HashPassword within a hashing slot.
func (s *Service) hashPassword(ctx context.Context, password string) (string, error) {
	release, err := s.hashSlot(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	return HashPassword(password)
}

// verifyPassword is VerifyPassword within a hashing slot.
func (s *Service) verifyPassword(ctx context.Context, encoded, password string) (bool, error) {
	release, err := s.hashSlot(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	return VerifyPassword(encoded, password)
}

// normalEmail is the form an email is counted by in the rate limits.
func normalEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// userByEmail returns the user with this email, if there is one. Spaces around the email, as autofill
// adds, do not matter, as in the rate limits (normalEmail); Postgres lower-cases it, as it did the
// stored one.
func (s *Service) userByEmail(ctx context.Context, email string) (db.User, bool, error) {
	email = strings.TrimSpace(email)
	var (
		u     db.User
		found bool
	)
	err := s.cfg.Store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		u, err = q.GetUserByEmail(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("look up the email: %w", err)
		}
		found = true
		return nil
	})
	if err != nil {
		return db.User{}, false, fmt.Errorf("auth: read the user: %w", err)
	}
	return u, found, nil
}

// actorFor is the user's actor in the workspace; false when they are no member of it.
func (s *Service) actorFor(ctx context.Context, ws, userID uuid.UUID) (*command.Actor, bool, error) {
	actor, err := workspace.ActorFor(ctx, s.cfg.Store, ws, userID)
	if errors.Is(err, workspace.ErrNotMember) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("auth: %w", err)
	}
	return actor, true, nil
}

// run runs one of the service's own commands and returns its output.
func run[Out any](ctx context.Context, s *Service, actor *command.Actor, name string, in any) (Out, error) {
	var zero Out
	r, err := s.layer.Run(ctx, actor, name, in, command.Options{})
	if err != nil {
		return zero, err //nolint:wrapcheck // the layer's errors carry the command's name already
	}
	out, ok := r.Output.(Out)
	if !ok {
		return zero, fmt.Errorf("auth: %s: output is %T", name, r.Output)
	}
	return out, nil
}
