package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/secret"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Session is a signed-in session in one workspace.
type Session struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Workspace uuid.UUID
	ExpiresAt time.Time
	hash      []byte
}

// User is the signed-in person.
type User struct {
	ID     uuid.UUID `json:"id"`
	Email  string    `json:"email"`
	Name   string    `json:"name"`
	Locale string    `json:"locale"`
}

// Me is who is signed in, where, and as what: the user, the workspace, their role and business-line
// access there, and the CSRF token their writes carry.
type Me struct {
	User      User                `json:"user"`
	Workspace workspace.Workspace `json:"workspace"`
	Role      command.Role        `json:"role" enum:"owner,admin,member"`
	Access    workspace.Access    `json:"access"`
	CSRFToken string              `json:"csrfToken" doc:"Send it in the X-CSRF-Token header of every write made with the session cookie."`
}

// SignedIn is a new session: who it is for, and the token the session cookie carries.
type SignedIn struct {
	Me      Me
	Token   string
	Session Session
}

// CSRFToken is the session's CSRF token.
func (s *Service) CSRFToken(sess *Session) string { return csrfToken(s.cfg.SessionKey, sess.hash) }

// CheckCSRF refuses a cookie-authenticated write whose X-CSRF-Token is not the session's (ErrCSRF).
func (s *Service) CheckCSRF(sess *Session, sent string) error {
	if !checkCSRF(s.cfg.SessionKey, sess.hash, sent) {
		return ErrCSRF
	}
	return nil
}

// The ways a session is made (sessions.method).
const (
	// MethodPassword: email and password, an invite or a password link.
	MethodPassword = "password"
	// MethodOIDC: the workspace's OpenID Connect provider.
	MethodOIDC = "oidc"
)

// sessionCreateInput is the input of session.create: how the actor, who signs in, did. With a
// provider (method oidc), the identity they signed in as, and whether it is linked to them in the same
// transaction (their first sign-in with it). The event records these and nothing else: never a token,
// nor a claim other than the subject.
type sessionCreateInput struct {
	Method  string `json:"method"`
	Issuer  string `json:"issuer,omitempty"`
	Subject string `json:"subject,omitempty"`
	Link    bool   `json:"linked,omitempty"`
}

// sessionOutput is a session a command created. The token is unexported, so it never reaches the event
// log or an idempotency key.
type sessionOutput struct {
	SessionID uuid.UUID `json:"sessionId"`
	ExpiresAt time.Time `json:"expiresAt"`

	token string
	hash  []byte
}

func (o *sessionOutput) session(actor *command.Actor) Session {
	return Session{ID: o.SessionID, UserID: actor.ID, Workspace: actor.Workspace, ExpiresAt: o.ExpiresAt, hash: o.hash}
}

// sessionCreate signs the actor in: a new session in their workspace, made with a password or, with
// the identity linked first when asked, with the workspace's provider.
func (s *Service) sessionCreate() command.Command {
	return command.Define(command.Info{Name: "session.create", Permission: command.PermAccount, Summary: "Sign in"},
		func(ctx context.Context, tx command.Tx, actor *command.Actor, in sessionCreateInput) (sessionOutput, []command.EntityRef, error) {
			if in.Method == MethodPassword {
				if err := passwordsAllowedTx(ctx, tx.Q, actor.Workspace); err != nil {
					return sessionOutput{}, nil, err
				}
			}
			if in.Method == MethodOIDC && in.Link {
				if err := s.insertIdentity(ctx, tx.Q, actor.ID, in.Issuer, in.Subject); err != nil {
					return sessionOutput{}, nil, err
				}
			}
			out, err := s.newSession(ctx, tx.Q, actor.ID, actor.Workspace, in.Method)
			if err != nil {
				return sessionOutput{}, nil, err
			}
			return out, []command.EntityRef{{Type: "session", ID: out.SessionID}, {Type: "user", ID: actor.ID}}, nil
		})
}

// newSession stores a new session of the user in the workspace, made by the method, dropping the
// user's expired ones. A provider's session ends ProviderSessionLifetime after it is made, however it
// is used (R-4.5.29); a password session only slides.
func (s *Service) newSession(ctx context.Context, q *db.Queries, userID, ws uuid.UUID, method string) (sessionOutput, error) {
	now := s.now()
	if err := q.DeleteExpiredSessions(ctx, db.DeleteExpiredSessionsParams{UserID: userID, Now: now}); err != nil {
		return sessionOutput{}, fmt.Errorf("drop expired sessions: %w", err)
	}
	token, hash := secret.New("")
	id, err := uuid.NewV7()
	if err != nil {
		return sessionOutput{}, fmt.Errorf("session id: %w", err)
	}
	out := sessionOutput{SessionID: id, ExpiresAt: now.Add(SessionLifetime), token: token, hash: hash}
	var end *time.Time
	if method == MethodOIDC {
		out.ExpiresAt = now.Add(ProviderSessionLifetime)
		end = &out.ExpiresAt
	}
	err = q.InsertSession(ctx, db.InsertSessionParams{
		ID: id, TokenHash: hash, UserID: userID, WorkspaceID: ws, Now: now, ExpiresAt: out.ExpiresAt, Method: method, AbsoluteExpiresAt: end,
	})
	if err != nil {
		return sessionOutput{}, fmt.Errorf("store the session: %w", err)
	}
	return out, nil
}

// sessionRevokeInput is the input of session.revoke.
type sessionRevokeInput struct {
	SessionID uuid.UUID `json:"sessionId"`
}

type sessionRevokeOutput struct {
	SessionID uuid.UUID `json:"sessionId"`
}

// sessionRevoke signs the actor out of one of their sessions.
func (*Service) sessionRevoke() command.Command {
	return command.Define(command.Info{Name: "session.revoke", Permission: command.PermAccount, Summary: "Sign out"},
		func(ctx context.Context, tx command.Tx, _ *command.Actor, in sessionRevokeInput) (sessionRevokeOutput, []command.EntityRef, error) {
			if _, err := tx.Q.DeleteSession(ctx, in.SessionID); err != nil {
				return sessionRevokeOutput{}, nil, fmt.Errorf("delete the session: %w", err)
			}
			return sessionRevokeOutput(in), []command.EntityRef{{Type: "session", ID: in.SessionID}}, nil
		})
}

// maxPasswordBytes bounds what a sign-in hashes: no stored password is longer (4 bytes per character
// at most), so anything longer is wrong without hashing it.
const maxPasswordBytes = 4 * MaxPasswordLength

// Login signs a person in to the workspace with their email and password; in a workspace in oidc mode
// it is ErrPasswordSignInDisabled, whatever the email and password. A wrong email, a wrong
// password and a user who is no member of the workspace all answer ErrInvalidCredentials, after the
// same work. Attempts are limited per client address (all of them) and per email (the failed ones):
// beyond the limits it answers ErrTooManyAttempts without checking anything. The per-email attempt is
// counted before the password is checked and given back unless the sign-in failed, so concurrent
// attempts cannot all pass the limit before any of them is counted. A failed sign-in is an expected
// outcome, never logged as an error.
func (s *Service) Login(ctx context.Context, ws uuid.UUID, email, password, clientIP string) (SignedIn, error) {
	key := normalEmail(email)
	if !s.loginEmail.take(key) {
		return SignedIn{}, ErrTooManyAttempts
	}
	if !s.loginIP.take(clientIP) {
		s.loginEmail.giveBack(key)
		return SignedIn{}, ErrTooManyAttempts
	}
	signed, err := s.login(ctx, ws, email, password)
	if !errors.Is(err, ErrInvalidCredentials) {
		s.loginEmail.giveBack(key) // only failed sign-ins stay counted
	}
	return signed, err
}

func (s *Service) login(ctx context.Context, ws uuid.UUID, email, password string) (SignedIn, error) {
	if err := s.passwordsAllowed(ctx, ws); err != nil {
		return SignedIn{}, err
	}
	u, found, err := s.userByEmail(ctx, email)
	if err != nil {
		return SignedIn{}, err
	}
	hash := dummyHash()
	if found && u.PasswordHash != nil {
		hash = *u.PasswordHash
	}
	if len(password) > maxPasswordBytes {
		password = password[:maxPasswordBytes] // still hashed, so the answer takes as long; it cannot match
		found = false
	}
	ok, err := s.verifyPassword(ctx, hash, password)
	if expected, isExpected := errors.AsType[*command.Error](err); isExpected {
		return SignedIn{}, expected // no hashing slot free
	}
	if err != nil {
		return SignedIn{}, fmt.Errorf("auth: check the password of user %s: %w", u.ID, err)
	}
	if !found || u.PasswordHash == nil || !ok {
		return SignedIn{}, ErrInvalidCredentials
	}
	actor, member, err := s.actorFor(ctx, ws, u.ID)
	if err != nil {
		return SignedIn{}, err
	}
	if !member {
		return SignedIn{}, ErrInvalidCredentials
	}
	out, err := run[sessionOutput](ctx, s, actor, "session.create", sessionCreateInput{Method: MethodPassword})
	if err != nil {
		return SignedIn{}, err
	}
	return s.signedIn(ctx, actor, &out)
}

// signedIn is the answer to a new session.
func (s *Service) signedIn(ctx context.Context, actor *command.Actor, out *sessionOutput) (SignedIn, error) {
	sess := out.session(actor)
	me, err := s.Me(ctx, actor, &sess)
	if err != nil {
		return SignedIn{}, err
	}
	return SignedIn{Me: me, Token: out.token, Session: sess}, nil
}

// Authenticate returns the live session of the token in the workspace and the actor it signs in: the
// user with their role and line access as their membership says now. A session of another workspace,
// an expired one, a revoked one and one whose user is no longer a member are all
// command.ErrUnauthenticated, as is a provider's session past its fixed end (R-4.5.29). A session of a
// member seen after touchInterval slides its expiry to SessionLifetime from now, never past a fixed
// end; one whose user is no member never slides.
func (s *Service) Authenticate(ctx context.Context, ws uuid.UUID, token string) (Session, *command.Actor, error) {
	hash, ok := ParseToken(token)
	if !ok {
		return Session{}, nil, command.ErrUnauthenticated
	}
	now := s.now()
	var (
		row   db.Session
		found bool
	)
	err := s.cfg.Store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		row, err = q.GetSession(ctx, db.GetSessionParams{TokenHash: hash, WorkspaceID: ws, Now: now})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the session: %w", err)
		}
		found = true
		return nil
	})
	if err != nil {
		return Session{}, nil, fmt.Errorf("auth: %w", err)
	}
	if !found {
		return Session{}, nil, command.ErrUnauthenticated
	}
	// Membership first: a session whose user is no member never slides (R-4.5.5).
	actor, member, err := s.actorFor(ctx, ws, row.UserID)
	if err != nil {
		return Session{}, nil, err
	}
	if !member {
		return Session{}, nil, command.ErrUnauthenticated
	}
	if now.Sub(row.LastSeen) >= touchInterval {
		expires := now.Add(SessionLifetime)
		if row.AbsoluteExpiresAt != nil && row.AbsoluteExpiresAt.Before(expires) {
			expires = *row.AbsoluteExpiresAt
		}
		var touched int64
		err = s.cfg.Store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
			var terr error
			touched, terr = q.TouchSession(ctx, db.TouchSessionParams{ID: row.ID, Now: now, ExpiresAt: expires})
			return terr //nolint:wrapcheck // wrapped below
		})
		if err != nil {
			return Session{}, nil, fmt.Errorf("auth: touch the session: %w", err)
		}
		// Ended since it was read (signed out in another tab, a password reset, the member removed).
		if touched == 0 {
			return Session{}, nil, command.ErrUnauthenticated
		}
		row.LastSeen, row.ExpiresAt = now, expires
	}
	return Session{ID: row.ID, UserID: row.UserID, Workspace: ws, ExpiresAt: row.ExpiresAt, hash: hash}, actor, nil
}

// Logout ends the session.
func (s *Service) Logout(ctx context.Context, actor *command.Actor, sess *Session) error {
	_, err := run[sessionRevokeOutput](ctx, s, actor, "session.revoke", sessionRevokeInput{SessionID: sess.ID})
	return err
}

// Me is who the session signs in.
func (s *Service) Me(ctx context.Context, actor *command.Actor, sess *Session) (Me, error) {
	w, err := workspace.NewReader(s.cfg.Store).Current(ctx, actor)
	if err != nil {
		return Me{}, fmt.Errorf("auth: %w", err)
	}
	var u db.User
	err = s.cfg.Store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
		var qerr error
		if u, qerr = q.GetUser(ctx, actor.ID); qerr != nil {
			return fmt.Errorf("read the user: %w", qerr)
		}
		return nil
	})
	if err != nil {
		return Me{}, fmt.Errorf("auth: %w", err)
	}
	access := workspace.Access{AllLines: actor.HasAllLines(), BusinessLines: []uuid.UUID{}}
	if !access.AllLines {
		access.BusinessLines = slices.Clone(actor.Lines.Lines)
	}
	return Me{
		User:      userFrom(&u),
		Workspace: w, Role: actor.Role, Access: access, CSRFToken: s.CSRFToken(sess),
	}, nil
}
