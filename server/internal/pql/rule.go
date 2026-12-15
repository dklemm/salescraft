package pql

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The bounds of a rule (docs/SPEC.md R-3.10.8).
const (
	MaxName       = 100
	MinScore      = 1
	MaxScore      = 100
	MaxConditions = 10
	MaxProperty   = 100
	MaxCount      = 1000
	MaxWithinDays = 365
)

// typePattern is a signal type's (docs/SPEC.md R-3.10.4), so a condition names only types an event
// can have.
var typePattern = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

// The expected outcomes of the rule commands (docs/SPEC.md §5.3).
var (
	// ErrRuleNotFound: no such rule in this workspace, or one of a line hidden from the actor.
	ErrRuleNotFound = command.NotFound("pql_rule_not_found", "no such PQL rule in this workspace")
	// ErrRuleDeleted: the rule is deleted, so it changes no more.
	ErrRuleDeleted = &command.Error{Kind: command.KindConflict, Code: "pql_rule_deleted", Detail: "the PQL rule is deleted"}
)

// PQLRule is a PQL rule as the API shows it, and as Evaluate applies it.
type PQLRule struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	ID             uuid.UUID      `json:"id"`
	ProductID      uuid.UUID      `json:"productId"`
	BusinessLineID uuid.UUID      `json:"businessLineId" doc:"The product's business line"`
	Name           string         `json:"name"`
	Score          int            `json:"score" minimum:"1" maximum:"100" doc:"The PQL score a match gives the lead; a lead matching several rules gets the highest"`
	Conditions     []PQLCondition `json:"conditions" nullable:"false" doc:"All of them hold for a lead to match"`
	Active         bool           `json:"active" doc:"false: kept, but no lead is evaluated with it"`
	Version        int64          `json:"version" doc:"Send it as If-Match with pql_rule.update"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
	DeletedAt      *time.Time     `json:"deletedAt,omitempty" doc:"When the rule was deleted; absent while it is in use"`
}

// ruleFrom is the stored rule as the API shows it. Its conditions were validated before they were
// stored; ones that no longer decode (a programming error) are an error.
func ruleFrom(r *db.PqlRule) (PQLRule, error) {
	var conds []PQLCondition
	if err := json.Unmarshal(r.Conditions, &conds); err != nil {
		return PQLRule{}, fmt.Errorf("pql: rule %s: decode its conditions: %w", r.ID, err)
	}
	return PQLRule{
		ID: r.ID, ProductID: r.ProductID, BusinessLineID: r.BusinessLineID, Name: r.Name, Score: int(r.Score),
		Conditions: command.NonNil(conds), Active: r.Active, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		DeletedAt: r.DeletedAt,
	}, nil
}

// checkName refuses a blank name, an overlong one, or one with control characters.
func checkName(name string) error {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > MaxName || strings.ContainsFunc(n, unicode.IsControl) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("name: 1 to %d characters, not blank, no control characters", MaxName))
	}
	return nil
}

// checkScore refuses a score outside 1 to 100.
func checkScore(score int) error {
	if score < MinScore || score > MaxScore {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("score: %d to %d", MinScore, MaxScore))
	}
	return nil
}

// ValidateConditions checks a rule's conditions against the closed schema of docs/SPEC.md R-3.10.8:
// 1 to 10 of them; each of a known kind with a signal type, and exactly the fields of its kind. The
// problem names the condition by its position (conditions[0] is the first).
func ValidateConditions(conds []PQLCondition) error {
	if len(conds) == 0 || len(conds) > MaxConditions {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("conditions: 1 to %d", MaxConditions))
	}
	for i := range conds {
		if problem := conditionProblem(&conds[i]); problem != "" {
			return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("conditions[%d]: %s", i, problem))
		}
	}
	return nil
}

func conditionProblem(c *PQLCondition) string {
	if !typePattern.MatchString(c.Type) {
		return "type: a signal type, ^[a-z][a-z0-9_.]{0,63}$"
	}
	hasProperty, hasCount := c.Property != "" || c.Value != nil, c.Count != 0 || c.WithinDays != 0
	switch c.Kind {
	case KindEvent:
		if hasProperty || hasCount {
			return "an event condition has a type only"
		}
	case KindPropertyAtLeast:
		switch {
		case hasCount:
			return "a property_at_least condition has no count and no withinDays"
		case c.Property == "" || utf8.RuneCountInString(c.Property) > MaxProperty || strings.ContainsFunc(c.Property, unicode.IsControl):
			return fmt.Sprintf("property: 1 to %d characters, no control characters", MaxProperty)
		case c.Value == nil:
			return "value: required, a decimal such as \"3\""
		}
	case KindCountAtLeast:
		switch {
		case hasProperty:
			return "a count_at_least condition has no property and no value"
		case c.Count < 1 || c.Count > MaxCount:
			return fmt.Sprintf("count: 1 to %d", MaxCount)
		case c.WithinDays < 1 || c.WithinDays > MaxWithinDays:
			return fmt.Sprintf("withinDays: 1 to %d", MaxWithinDays)
		}
	default:
		return "kind: event, property_at_least or count_at_least"
	}
	return ""
}
