// docs/SPEC.md R-5.1.9 and R-5.1.12: a business line as every record screen shows it: its colour's dot
// beside its name (a pill in tables), "Archived" when it is archived, and "not available" for a line
// the reader cannot see.
import { screen } from '@testing-library/react';
import type { ReactNode } from 'react';

import { fakeServer, LINE_A, LINE_OLD } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { LineName } from './dialogs';

function show(ui: ReactNode) {
  renderWith(<p>{ui}</p>, fakeServer({}).api);
  return screen.getByRole('paragraph');
}

describe('LineName', () => {
  it('shows the line’s colour beside its name, inline by default', () => {
    const p = show(<LineName line={LINE_A} />);
    expect(p).toHaveTextContent(/^Consulting$/);
    const line = p.querySelector('[data-colour]');
    expect(line).toHaveAttribute('data-colour', 'indigo');
    expect(line?.className).toMatch(/inline/);
    expect(line?.querySelector('[aria-hidden="true"]')).toBeEmptyDOMElement();
  });

  it('is a pill on request, and marks an archived line', () => {
    const p = show(<LineName line={LINE_OLD} variant="badge" />);
    expect(p).toHaveTextContent(/^Training Archived$/);
    const line = p.querySelector('[data-colour]');
    expect(line).toHaveAttribute('data-colour', 'amber');
    expect(line?.className).toMatch(/badge/);
  });

  it('says a line the reader cannot see is not available, without a colour', () => {
    const p = show(<LineName line={undefined} />);
    expect(p.querySelector('[data-colour]')).toBeNull();
    expect(p.textContent).not.toBe('');
  });
});
