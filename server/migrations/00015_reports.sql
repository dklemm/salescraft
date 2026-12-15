-- Reports (docs/SPEC.md §3.16; docs/proposals/reports.md §3.3): no new tables. Reports sum the deals'
-- stored values in SQL (package server/internal/report), each deal's weighted value rounded on its own,
-- exactly as deal.Weighted rounds it, so a report's stage totals equal the board's and the deal page's.

-- +goose Up

-- value × pct / 100, rounded half to even to a whole minor unit: money.MulRound(value, money.Percent(pct))
-- in SQL, pinned to it by a property test (server/internal/report/weighted_test.go). In numeric, so the
-- product never overflows, and with div and mod, which truncate towards zero (a numeric division would
-- round at a scale of its own choosing). Postgres's round() rounds half away from zero, hence the
-- explicit rule: away from zero beyond the half, and at the half only when the quotient is odd.
CREATE FUNCTION money_mul_round_pct(value bigint, pct smallint) RETURNS bigint
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
    RETURN (
        SELECT (div(p, 100)
                + CASE WHEN abs(mod(p, 100)) * 2 > 100 OR (abs(mod(p, 100)) * 2 = 100 AND mod(div(p, 100), 2) <> 0)
                       THEN sign(p) ELSE 0 END)::bigint
        FROM (SELECT value::numeric * pct AS p) AS product
    );
