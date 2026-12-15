// The board's card elements (Board.tsx): kept while mounted, gone once a card leaves the board, so a
// board left open all day holds no detached elements.
import { render } from '@testing-library/react';

import { track } from './elements';

function Cards({ ids, elements }: { ids: readonly string[]; elements: Map<string, HTMLElement> }) {
  return (
    <ul>
      {ids.map((id) => (
        <li key={id} ref={(element) => (element ? track(elements, id, element) : undefined)}>
          {id}
        </li>
      ))}
    </ul>
  );
}

describe('track', () => {
  it('keeps each mounted element, through re-renders with a new callback', () => {
    const elements = new Map<string, HTMLElement>();
    const view = render(<Cards ids={['a', 'b']} elements={elements} />);
    const a = elements.get('a');
    expect(a?.textContent).toBe('a');
    view.rerender(<Cards ids={['a', 'b']} elements={elements} />);
    expect(elements.get('a')).toBe(a);
    expect([...elements.keys()].sort()).toEqual(['a', 'b']);
  });

  it('lets go of an element once it leaves', () => {
    const elements = new Map<string, HTMLElement>();
    const view = render(<Cards ids={['a', 'b']} elements={elements} />);
    view.rerender(<Cards ids={['b']} elements={elements} />);
    expect([...elements.keys()]).toEqual(['b']);
    view.unmount();
    expect(elements.size).toBe(0);
  });

  it('takes out only the element it put there', () => {
    const elements = new Map<string, HTMLElement>();
    const old = document.createElement('li');
    const fresh = document.createElement('li');
    const releaseOld = track(elements, 'a', old);
    track(elements, 'a', fresh);
    releaseOld();
    expect(elements.get('a')).toBe(fresh);
  });
});
