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

// sessionCreateInput is the input of session.create: nothing; the actor is who signs in.
type sessionCreateInput struct{}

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

// sessionCreate signs the actor in: a new session in their workspace.
func (s *Service) sessionCreate() command.Command {
	return command.Define(command.Info{Name: "session.create", Permission: command.PermAccount, Summary: "Sign in"},
		func(ctx context.Context, tx command.Tx, actor *command.Actor, _ sessionCreateInput) (sessionOutput, []command.EntityRef, error) {
			out, err := s.newSession(ctx, tx.Q, actor.ID, actor.Workspace)
			if err != nil {
				return sessionOutput{}, nil, err
			}
			return out, []command.EntityRef{{Type: "session", ID: out.SessionID}, {Type: "user", ID: actor.ID}}, nil
		})
}

// newSession stores a new session of the user in the workspace, dropping the user's expired ones.
func (s *Service) newSession(ctx context.Context, q *db.Queries, userID, ws uuid.UUID) (sessionOutput, error) {
	now := s.now()
	if err := q.DeleteExpiredSessions(ctx, db.DeleteExpiredSessionsParams{UserID: userID, Now: now}); err != nil {
		return sessionOutput{}, fmt.Errorf("drop expired sessions: %w", err)
	}
	token, hash, err := newToken()
	if err != nil {
		return sessionOutput{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return sessionOutput{}, fmt.Errorf("session id: %w", err)
	}
	out := sessionOutput{SessionID: id, ExpiresAt: now.Add(SessionLifetime), token: token, hash: hash}
	err = q.InsertSession(ctx, db.InsertSessionParams{ID: id, TokenHash: hash, UserID: userID, WorkspaceID: ws, Now: now, ExpiresAt: out.ExpiresAt})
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

// Login signs a person in to the workspace with their email and password. A wrong email, a wrong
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
	out, err := run[sessionOutput](ctx, s, actor, "session.create", sessionCreateInput{})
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
// command.ErrUnauthenticated. A session of a member seen after touchInterval slides its expiry to
// SessionLifetime from now; one whose user is no member never slides.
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
		row.LastSeen, row.ExpiresAt = now, now.Add(SessionLifetime)
		err = s.cfg.Store.WithGlobal(ctx, func(q *db.Queries, _ pgx.Tx) error {
			return q.TouchSession(ctx, db.TouchSessionParams{ID: row.ID, Now: now, ExpiresAt: row.ExpiresAt})
		})
		if err != nil {
			return Session{}, nil, fmt.Errorf("auth: touch the session: %w", err)
		}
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
		User:      User{ID: u.ID, Email: u.Email, Name: u.Name, Locale: u.Locale},
		Workspace: w, Role: actor.Role, Access: access, CSRFToken: s.CSRFToken(sess),
	}, nil
}
