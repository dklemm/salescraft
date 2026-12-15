import { render, screen } from '@testing-library/react';

import { LINE_COLOURS, lineColourTokens } from '../theme/lineColours';
import { LineBadge } from './LineBadge';
import css from './LineBadge.module.css?raw';

describe('LineBadge', () => {
  it.each(LINE_COLOURS)('shows %s as a dot beside the name, the name alone read out', (colour) => {
    render(
      <p>
        <LineBadge colour={colour}>Consulting</LineBadge>
      </p>,
    );
    const badge = screen.getByText('Consulting').parentElement;
    expect(badge).toHaveAttribute('data-colour', colour);
    expect(screen.getByRole('paragraph')).toHaveTextContent(/^Consulting$/);
    const dot = badge?.firstElementChild;
    expect(dot).toHaveAttribute('aria-hidden', 'true');
    expect(dot).toBeEmptyDOMElement();
  });

  it('is a pill by default and inline on request', () => {
    const { rerender } = render(<LineBadge colour="teal">SaaS</LineBadge>);
    const badge = () => screen.getByText('SaaS').parentElement;
    expect(badge()?.className).toMatch(/badge/);
    rerender(
      <LineBadge colour="teal" variant="inline">
        SaaS
      </LineBadge>,
    );
    expect(badge()?.className).toMatch(/inline/);
    expect(badge()?.className).not.toMatch(/badge/);
    expect(badge()?.firstElementChild).toHaveAttribute('aria-hidden', 'true');
    expect(badge()).toHaveAttribute('data-colour', 'teal');
  });

  // The pill's shape comes from Badge's one definition, so a line pill and a status badge side by side
  // in a table have the same geometry.
  it("takes the pill's shape from Badge", () => {
    const rule = /\.badge\s*\{([^}]*)\}/.exec(css)?.[1] ?? '';
    expect(rule.trim()).toBe("composes: badge from './Badge.module.css';");
  });

  // Under Vitest the module stub names every key, so the variant's class is checked against the
  // stylesheet: a variant without a rule would set no class in the app.
  it.each(['badge', 'inline'])('has a rule for the %s variant', (variant) => {
    expect(css).toMatch(new RegExp(`^\\.${variant}\\s*\\{`, 'm'));
  });

  // The gap is the variant's alone: a gap on .line would override the pill's (Badge's) one.
  it('leaves the gap to the variants', () => {
    const line = /^\.line\s*\{([^}]*)\}/m.exec(css)?.[1] ?? '';
    expect(line).not.toContain('gap');
  });

  // Every colour has its rules, reading its own tokens: a colour added to the list without them would
  // show no dot.
  it.each(LINE_COLOURS)('has the stylesheet rules of %s', (colour) => {
    const { solid, subtle, text } = lineColourTokens(colour);
    const rule = (selector: string) =>
      new RegExp(`${selector.replace(/[.[\]']/g, '\\$&')}\\s*\\{([^}]*)\\}`).exec(css)?.[1] ?? '';
    expect(rule(`.line[data-colour='${colour}'] .dot`)).toContain(`background: var(${solid});`);
    const badge = rule(`.badge[data-colour='${colour}']`);
    expect(badge).toContain(`background: var(${subtle});`);
    expect(badge).toContain(`color: var(${text});`);
  });
});
