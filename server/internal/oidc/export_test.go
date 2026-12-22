package oidc

import (
	"context"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// FlowState is the state cookie's content, for tests that forge one.
type FlowState = flowState

// CallbackParams is the callback's query as parseCallback reads it.
type CallbackParams = callbackParams

// ParseCallback is parseCallback.
func ParseCallback(rawQuery string) (CallbackParams, error) { return parseCallback(rawQuery) }

// OpenState opens a state cookie's value with the service's key.
func (s *Service) OpenState(ws uuid.UUID, value string, now time.Time) (FlowState, error) {
	return openState(s.state, ws, value, now)
}

// SealState seals a state with the service's key, as Start does.
func (s *Service) SealState(ws uuid.UUID, st *FlowState) string { return sealState(s.state, ws, st) }

// NewFlowState is newFlowState.
func NewFlowState(purpose, issuer string, user uuid.UUID, now time.Time) FlowState {
	return newFlowState(purpose, issuer, user, now)
}

// VerifyIDToken verifies a raw ID token as the callback does (Flow.verify), for the provider at issuer
// (its keys through the service's key cache) and the client, with the nonce.
func (s *Service) VerifyIDToken(ctx context.Context, issuer, clientID, nonce, raw string) (Claims, error) {
	gp, err := s.discovery.Provider(ctx, issuer)
	if err != nil {
		return Claims{}, err
	}
	return s.verifyToken(ctx, gp, issuer, clientID, nonce, raw)
}

// CheckToken is checkToken.
func CheckToken(tok *gooidc.IDToken, clientID, nonce string, now time.Time) (Claims, error) {
	return checkToken(tok, clientID, nonce, now)
}

// CommandFailedReason is the reason commandFailed gives the browser for the purpose and the error.
func CommandFailedReason(purpose string, err error) string {
	return (*Flow)(nil).commandFailed(purpose, err).result
}

// JoinInput is membership.join's input, for tests that run the command directly.
type JoinInput = joinInput

// JoinCommand is membership.join, which only the flow's own layer runs.
func (s *Service) JoinCommand() command.Command { return s.joinCommand() }

// HTTPSURL is httpsURL.
func HTTPSURL(s string) bool { return httpsURL(s) }
