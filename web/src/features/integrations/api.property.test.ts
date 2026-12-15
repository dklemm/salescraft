// docs/SPEC.md R-5.1.19: a capture token's last day, chosen on the reader's clock, becomes its expiry and
// reads back as the same day; a token's status follows its revocation and expiry; the `curl` example
// carries the token, the line and a body that is JSON. Properties over days from year 1000 to 9999.
import fc from 'fast-check';

import { isIsoDate } from '../records/CustomFieldInput';
import { localDay } from '../../i18n/format';
import { curlExample, dayProblem, expiryOf, lastDayOf, tokenState } from './api';

const day = fc
  .date({ min: new Date('1000-01-01T12:00:00Z'), max: new Date('9999-12-30T12:00:00Z'), noInvalidDate: true })
  .map(localDay);

describe('a token’s last day and its expiry', () => {
  it('reads back as the day chosen, on the reader’s clock', () => {
    fc.assert(
      fc.property(day, (d) => {
        expect(isIsoDate(d)).toBe(true);
        expect(lastDayOf(expiryOf(d))).toBe(d);
      }),
      { numRuns: 2000 },
    );
  });

  it('expires after every moment of the day chosen, and at the start of the next', () => {
    fc.assert(
      fc.property(day, fc.integer({ min: 0, max: 23 }), fc.integer({ min: 0, max: 59 }), (d, h, m) => {
        const [y = 0, mo = 1, da = 1] = d.split('-').map(Number);
        const during = new Date(0);
        during.setFullYear(y, mo - 1, da);
        during.setHours(h, m, 59, 999);
        const expiry = new Date(expiryOf(d));
        expect(expiry.getTime()).toBeGreaterThan(during.getTime());
        expect(localDay(expiry)).not.toBe(d);
      }),
      { numRuns: 1000 },
    );
  });

  it('is refused only when not a real day or before today', () => {
    fc.assert(
      fc.property(day, day, (typed, today) => {
        expect(dayProblem(typed, today)).toBe(typed < today ? 'past' : 'none');
      }),
    );
    expect(dayProblem('', '2026-12-15')).toBe('none');
    expect(dayProblem('2026-12-15', '2026-12-15')).toBe('none');
    expect(dayProblem('2026-02-30', '2026-01-01')).toBe('invalid');
    expect(dayProblem('31.12.2026', '2026-01-01')).toBe('invalid');
  });
});

describe('a token’s status', () => {
  const now = new Date('2026-12-15T12:00:00Z');
  it('is revoked once revoked, whatever its expiry; else expired from its expiry on', () => {
    fc.assert(
      fc.property(
        fc.option(fc.integer({ min: -1e10, max: 1e10 }), { nil: undefined }),
        fc.boolean(),
        (offset, revoked) => {
          const token = {
            ...(offset !== undefined && { expiresAt: new Date(now.getTime() + offset).toISOString() }),
            ...(revoked && { revokedAt: '2026-12-01T00:00:00Z' }),
          };
          const want = revoked ? 'revoked' : offset !== undefined && offset <= 0 ? 'expired' : 'active';
          expect(tokenState(token, now)).toBe(want);
        },
      ),
    );
  });
});

describe('the curl example', () => {
  const token = fc.stringMatching(/^crmc_[A-Za-z0-9_-]{43}$/);
  it('carries the token, the line and a JSON body, each inside single quotes', () => {
    fc.assert(
      fc.property(token, fc.uuid(), (tok, line) => {
        const curl = curlExample('https://acme.crm.example', tok, line);
        expect(curl.startsWith("curl -X POST 'https://acme.crm.example/v1/commands/capture.submit'")).toBe(
          true,
        );
        expect(curl).toContain(`'Authorization: Bearer ${tok}'`);
        const body = /-d '([^']*)'$/.exec(curl)?.[1] ?? '';
        expect(JSON.parse(body)).toMatchObject({
          businessLineId: line,
          person: { email: 'ada@example.com' },
        });
        // Every line but the last continues the command.
        const lines = curl.split('\n');
        expect(lines.slice(0, -1).every((l) => l.endsWith(' \\'))).toBe(true);
      }),
    );
  });
});
