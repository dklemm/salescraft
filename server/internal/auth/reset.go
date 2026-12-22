package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/i18n"
	"github.com/chaordic-io/crm/server/internal/secret"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The purposes of a one-time password link.
const (
	purposeReset = "reset"
	purposeSet   = "set"
)

// RequestReset asks for a password-reset link for the email in the workspace. It returns at once and
// tells the caller nothing: whether the email has an account here, and whether the limits per client
// address and per email were reached, look the same (no user enumeration). When the email belongs to a
// member of the workspace, the link (valid 1 hour, once) is emailed in the background, so the answer
// takes as long either way; in a workspace in oidc mode nothing is sent. A failure to send is logged at
// error level there.
func (s *Service) RequestReset(ctx context.Context, ws uuid.UUID, email, clientIP string) {
	key := normalEmail(email)
	if !s.resetIP.take(clientIP) || !s.resetEmail.take(key) {
		return
	}
	ctx = context.WithoutCancel(ctx) // the request ends before the email is sent; its trace goes on
	s.background.Go(func() {
		if err := s.sendReset(ctx, ws, email); err != nil {
			s.cfg.Logger.ErrorContext(ctx, "password reset email failed", "error", err.Error())
		}
	})
}

func (s *Service) sendReset(ctx context.Context, ws uuid.UUID, email string) error {
	err := s.passwordsAllowed(ctx, ws)
	if errors.Is(err, ErrPasswordSignInDisabled) {
		return nil // nothing to reset here: the workspace signs in with its provider
	}
	if err != nil {
		return err
	}
	u, found, err := s.userByEmail(ctx, email)
	if err != nil || !found {
		return err
	}
	actor, member, err := s.actorFor(ctx, ws, u.ID)
	if err != nil || !member {
		return err
	}
	_, err = run[resetRequestOutput](ctx, s, actor, "password_reset.request", resetRequestInput{})
	if errors.Is(err, ErrPasswordSignInDisabled) {
		return nil // switched to oidc meanwhile
	}
	return err
}

type resetRequestInput struct{}

type resetRequestOutput struct {
	TokenID uuid.UUID `json:"passwordTokenId"`
}

// resetRequest is password_reset.request, run as the user who asked: a reset link, emailed to them in
// their locale.
func (s *Service) resetRequest() command.Command {
	return command.Define(command.Info{Name: "password_reset.request", Permission: command.PermAccount, Summary: "Request a password reset"},
		func(ctx context.Context, tx command.Tx, actor *command.Actor, _ resetRequestInput) (resetRequestOutput, []command.EntityRef, error) {
			if err := passwordsAllowedTx(ctx, tx.Q, actor.Workspace); err != nil {
				return resetRequestOutput{}, nil, err
			}
			w, err := tx.Q.GetWorkspace(ctx, actor.Workspace)
			if err != nil {
				return resetRequestOutput{}, nil, fmt.Errorf("read the workspace: %w", err)
			}
			u, err := tx.Q.GetUser(ctx, actor.ID)
			if err != nil {
				return resetRequestOutput{}, nil, fmt.Errorf("read the user: %w", err)
			}
			id, token, err := s.passwordToken(ctx, tx, actor.Workspace, u.ID, purposeReset)
			if err != nil {
				return resetRequestOutput{}, nil, err
			}
			vars := map[string]string{"workspace": w.Name, "link": s.cfg.Origins.Link(w.Slug, ResetPasswordPath, token)}
			msg, err := render(u.Locale, i18n.ResetSubject, i18n.ResetBody, vars)
			if err != nil {
				return resetRequestOutput{}, nil, err
			}
			msg.To = u.Email
			if err := s.cfg.Mailer.Send(ctx, msg); err != nil {
				return resetRequestOutput{}, nil, fmt.Errorf("send the reset link: %w", err)
			}
			return resetRequestOutput{TokenID: id}, []command.EntityRef{{Type: "user", ID: u.ID}, {Type: "password_token", ID: id}}, nil
		})
}

// passwordToken stores a one-time password link for the user and returns its id and token.
func (s *Service) passwordToken(ctx context.Context, tx command.Tx, ws, userID uuid.UUID, purpose string) (uuid.UUID, string, error) {
	token, hash := secret.New("")
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("password link id: %w", err)
	}
	now := s.now()
	lifetime := ResetLifetime
	if purpose == purposeSet {
		lifetime = SetPasswordLifetime
	}
	err = tx.Q.InsertPasswordToken(ctx, db.InsertPasswordTokenParams{
		WorkspaceID: ws, ID: id, UserID: userID, Purpose: purpose, TokenHash: hash, CreatedAt: now, ExpiresAt: now.Add(lifetime),
	})
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("store the password link: %w", err)
	}
	return id, token, nil
}

// SetPasswordLink issues the first owner's one-time link to set their password (`crmd admin
// create-workspace`, through workspace.SetPasswordLinks), stored through the creating transaction. It
// works once, for SetPasswordLifetime, like a reset link.
func (s *Service) SetPasswordLink(ctx context.Context, tx command.Tx, w *workspace.Workspace, u *workspace.User) (string, error) {
	_, token, err := s.passwordToken(ctx, tx, w.ID, u.ID, purposeSet)
	if err != nil {
		return "", err
	}
	return s.cfg.Origins.Link(w.Slug, SetPasswordPath, token), nil
}

// SetPassword sets a new password (12 to 128 characters) with a one-time link (a reset link, or the
// first owner's set-password link) of this workspace, and signs the user in: every other session of
// theirs, in every workspace, ends, and so does every other password link issued before. A link that
// is unknown here, used, expired or older than the user's last password change is
// ErrPasswordLinkInvalid. In a workspace in oidc mode it is ErrPasswordSignInDisabled, whatever the
// link; a link of a workspace in password mode still works on that workspace's host.
func (s *Service) SetPassword(ctx context.Context, ws uuid.UUID, token, password string) (SignedIn, error) {
	if err := s.passwordsAllowed(ctx, ws); err != nil {
		return SignedIn{}, err
	}
	if err := CheckPasswordLength(password); err != nil {
		return SignedIn{}, command.Invalid(command.CodeInvalidInput, err.Error())
	}
	pt, err := s.passwordTokenByToken(ctx, ws, token)
	if err != nil {
		return SignedIn{}, err
	}
	actor, member, err := s.actorFor(ctx, ws, pt.UserID)
	if err != nil {
		return SignedIn{}, err
	}
	if !member {
		return SignedIn{}, ErrPasswordLinkInvalid
	}
	hash, err := s.hashPassword(ctx, password)
	if err != nil {
		return SignedIn{}, err
	}
	out, err := run[sessionOutput](ctx, s, actor, "password.set", passwordSetInput{TokenID: pt.ID, PasswordHash: hash})
	if err != nil {
		return SignedIn{}, err
	}
	return s.signedIn(ctx, actor, &out)
}

// passwordTokenByToken is the live password link with this token in the workspace.
func (s *Service) passwordTokenByToken(ctx context.Context, ws uuid.UUID, token string) (db.PasswordToken, error) {
	hash, ok := ParseToken(token)
	if !ok {
		return db.PasswordToken{}, ErrPasswordLinkInvalid
	}
	var pt db.PasswordToken
	err := s.cfg.Store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		pt, err = q.GetPasswordTokenByToken(ctx, db.GetPasswordTokenByTokenParams{WorkspaceID: ws, TokenHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPasswordLinkInvalid
		}
		if err != nil {
			return fmt.Errorf("read the password link: %w", err)
		}
		u, err := q.GetUser(ctx, pt.UserID)
		if err != nil {
			return fmt.Errorf("read the link's user: %w", err)
		}
		if u.PasswordVersion != pt.PasswordVersion {
			return ErrPasswordLinkInvalid // the password changed since the link was issued
		}
		return nil
	})
	if expected, ok := errors.AsType[*command.Error](err); ok {
		return db.PasswordToken{}, expected
	}
	if err != nil {
		return db.PasswordToken{}, fmt.Errorf("auth: %w", err)
	}
	if err := s.livePasswordToken(&pt); err != nil {
		return db.PasswordToken{}, err
	}
	return pt, nil
}

// livePasswordToken refuses a link that was used or has expired. A link issued before the user's
// password last changed is refused too, where the user is read (passwordTokenByToken, password.set).
func (s *Service) livePasswordToken(pt *db.PasswordToken) error {
	if pt.UsedAt != nil || !s.now().Before(pt.ExpiresAt) {
		return ErrPasswordLinkInvalid
	}
	return nil
}

// passwordSetInput is the input of password.set. The hash stays out of the event.
type passwordSetInput struct {
	TokenID      uuid.UUID `json:"passwordTokenId"`
	PasswordHash string    `json:"passwordHash"`
}

// EventArguments keeps the hash out of the event log.
func (in passwordSetInput) EventArguments() any {
	return struct {
		TokenID uuid.UUID `json:"passwordTokenId"`
	}{in.TokenID}
}

// passwordSet is password.set, run as the user: the new password, the link used up, every session of
// the user ended and a new one started.
func (s *Service) passwordSet() command.Command {
	return command.Define(command.Info{Name: "password.set", Permission: command.PermAccount, Summary: "Set a new password with a one-time link"},
		func(ctx context.Context, tx command.Tx, actor *command.Actor, in passwordSetInput) (sessionOutput, []command.EntityRef, error) {
			if err := passwordsAllowedTx(ctx, tx.Q, actor.Workspace); err != nil {
				return sessionOutput{}, nil, err
			}
			pt, err := tx.Q.LockPasswordToken(ctx, db.LockPasswordTokenParams{WorkspaceID: actor.Workspace, ID: in.TokenID})
			if err != nil {
				return sessionOutput{}, nil, fmt.Errorf("read the password link: %w", err)
			}
			if lerr := s.livePasswordToken(&pt); lerr != nil {
				return sessionOutput{}, nil, lerr // used meanwhile
			}
			n, err := tx.Q.SetUserPasswordAtVersion(ctx, db.SetUserPasswordAtVersionParams{
				ID: pt.UserID, PasswordHash: &in.PasswordHash, PasswordVersion: pt.PasswordVersion,
			})
			if err != nil {
				return sessionOutput{}, nil, fmt.Errorf("set the password: %w", err)
			}
			if n == 0 {
				return sessionOutput{}, nil, ErrPasswordLinkInvalid // the password changed since the link was issued
			}
			now := s.now()
			if err = tx.Q.UsePasswordToken(ctx, db.UsePasswordTokenParams{WorkspaceID: actor.Workspace, ID: pt.ID, Now: &now}); err != nil {
				return sessionOutput{}, nil, fmt.Errorf("use the password link: %w", err)
			}
			if _, err = tx.Q.DeleteUserSessions(ctx, pt.UserID); err != nil {
				return sessionOutput{}, nil, fmt.Errorf("end the sessions: %w", err)
			}
			out, err := s.newSession(ctx, tx.Q, pt.UserID, actor.Workspace, MethodPassword)
			if err != nil {
				return sessionOutput{}, nil, err
			}
			return out, []command.EntityRef{{Type: "user", ID: pt.UserID}, {Type: "password_token", ID: pt.ID}, {Type: "session", ID: out.SessionID}}, nil
		})
}
