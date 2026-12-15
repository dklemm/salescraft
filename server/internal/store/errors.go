package store

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// UniqueViolation reports whether err is Postgres refusing a duplicate in the named constraint or
// unique index: handlers turn it into their command's own conflict (e.g. a name taken).
func UniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

// ForeignKeyViolation reports whether err is Postgres refusing to delete or change a row that another
// row still refers to (or to insert one that refers to nothing), in the named constraint when one is
// given.
func ForeignKeyViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && (constraint == "" || pgErr.ConstraintName == constraint)
}

// Transient reports whether err is Postgres aborting a transaction that may succeed when run again
// from the start: a deadlock (40P01), where it chose this transaction to break a lock cycle, or a
// serialization failure (40001).
func Transient(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40P01" || pgErr.Code == "40001")
}

// StatementTimeout reports whether err is Postgres cancelling a statement that ran past the
// transaction's statement_timeout (57014, query_canceled).
func StatementTimeout(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "57014"
}
