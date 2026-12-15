// docs/SPEC.md R-5.2.3: money and decimals are formatted with Intl and read back in the person's
// locale, as integer minor units, never through a float; properties over all 12 locales.
import fc from 'fast-check';

import { LOCALES } from '../../i18n/locales';
import {
  currencyName,
  formatAmount,
  formatDecimal,
  formatMoney,
  MAX_MINOR,
  minorToDecimal,
  parseAmount,
  parseDecimal,
  separators,
} from './money';

const locale = fc.constantFrom(...LOCALES);
const exponent = fc.integer({ min: 0, max: 4 });
const minor = fc.integer({ min: -MAX_MINOR, max: MAX_MINOR });

describe('money (R-5.2.3)', () => {
  it('reads back every amount it writes, in every locale and exponent', () => {
    fc.assert(
      fc.property(locale, exponent, minor, (l, e, m) => {
        const parsed = parseAmount(l, formatAmount(l, m, e), e, { negative: true });
        expect(parsed).toEqual({ ok: true, value: m });
      }),
      { numRuns: 2000 },
    );
  });

  it('writes the amount exactly: the digits of the minor units, the point where the exponent says', () => {
    fc.assert(
      fc.property(exponent, minor, (e, m) => {
        const decimal = minorToDecimal(m, e);
        expect(decimal.replace(/[-.]/g, '').replace(/^0+(?=\d)/, '')).toBe(Math.abs(m).toString());
        expect(decimal.includes('.') ? decimal.length - decimal.indexOf('.') - 1 : 0).toBe(e);
        expect(parseDecimal('en-US', decimal)).toEqual({ ok: true, value: decimal });
      }),
    );
  });

  it('formats with the currency as the locale writes it', () => {
    expect(formatMoney('en-US', { amountMinor: 123456, currency: 'EUR' }, 2)).toBe('€1,234.56');
    expect(formatMoney('de-DE', { amountMinor: 123456, currency: 'EUR' }, 2)).toBe('1.234,56\u00a0€');
    expect(formatMoney('en-US', { amountMinor: 1234, currency: 'JPY' }, 0)).toBe('¥1,234');
    expect(formatMoney('en-US', { amountMinor: 1234, currency: 'BHD' }, 3)).toBe('BHD\u00a01.234');
    fc.assert(
      fc.property(locale, minor, (l, m) => {
        const text = formatMoney(l, { amountMinor: m, currency: 'EUR' }, 2);
        expect(text).toContain(formatAmount(l, Math.abs(m), 2));
      }),
    );
  });

  it('takes the decimal separator of the locale, and the point where the locale does not group with it', () => {
    expect(parseAmount('de-DE', '1.234,5', 2)).toEqual({ ok: true, value: 123450 });
    expect(parseAmount('fr', '1 234,5', 2)).toEqual({ ok: true, value: 123450 });
    expect(parseAmount('fr', '12.50', 2)).toEqual({ ok: true, value: 1250 });
    expect(parseAmount('de-CH', "1'234.50", 2)).toEqual({ ok: true, value: 123450 });
    expect(parseAmount('de-CH', '1’234.50', 2)).toEqual({ ok: true, value: 123450 });
    expect(parseAmount('en-GB', ' 1,000 ', 0)).toEqual({ ok: true, value: 1000 });
    expect(parseAmount('sv', '−5', 0, { negative: true })).toEqual({ ok: true, value: -5 });
    // German groups with ".": it is never the point there.
    expect(parseAmount('de-DE', '12.50', 2)).toEqual({ ok: true, value: 125000 });
  });

  it('says why a text is no amount', () => {
    expect(parseAmount('en-US', '', 2)).toEqual({ ok: false, problem: 'invalid' });
    expect(parseAmount('en-US', 'abc', 2)).toEqual({ ok: false, problem: 'invalid' });
    expect(parseAmount('en-US', '1.2.3', 2)).toEqual({ ok: false, problem: 'invalid' });
    expect(parseAmount('en-US', '1.234', 2)).toEqual({ ok: false, problem: 'precision' });
    expect(parseAmount('en-US', '1.5', 0)).toEqual({ ok: false, problem: 'precision' });
    expect(parseAmount('en-US', '-1', 2)).toEqual({ ok: false, problem: 'negative' });
    expect(parseAmount('en-US', '90071992547409.92', 2)).toEqual({ ok: false, problem: 'range' });
    expect(parseAmount('en-US', '1'.repeat(40), 0)).toEqual({ ok: false, problem: 'range' });
    expect(parseAmount('en-US', '-0', 2)).toEqual({ ok: true, value: 0 });
  });

  it('never reads a text with a letter in it', () => {
    fc.assert(
      fc.property(locale, fc.string(), fc.constantFrom('e', 'x', 'E', '€', '$', '+'), (l, s, bad) => {
        expect(parseAmount(l, s + bad, 2, { negative: true }).ok).toBe(false);
        expect(parseDecimal(l, bad + s).ok).toBe(false);
      }),
    );
  });

  it('reads back every decimal it writes, every digit kept', () => {
    const decimal = fc
      .tuple(fc.boolean(), fc.bigInt({ min: 0n, max: 10n ** 15n }), fc.stringMatching(/^\d{0,18}$/))
      .map(([neg, whole, fraction]) => {
        const text = whole.toString() + (fraction === '' ? '' : `.${fraction}`);
        return neg && /[1-9]/.test(text) ? `-${text}` : text;
      });
    fc.assert(
      fc.property(locale, decimal, (l, d) => {
        expect(parseDecimal(l, formatDecimal(l, d))).toEqual({ ok: true, value: d });
      }),
      { numRuns: 1000 },
    );
  });

  it('knows each locale’s separators and names currencies in the language', () => {
    expect(separators('de-DE')).toEqual({ group: '.', decimal: ',' });
    expect(separators('en-US')).toEqual({ group: ',', decimal: '.' });
    expect(currencyName('de-DE', 'CHF')).toBe('Schweizer Franken');
    expect(currencyName('en-US', 'not a code')).toBe('not a code');
    expect(() => minorToDecimal(0.5, 2)).toThrow(RangeError);
  });
});
