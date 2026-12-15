import { renderHook } from '@testing-library/react';

import { useReturnFocus } from './useReturnFocus';

function button(name: string): HTMLButtonElement {
  const b = document.createElement('button');
  b.textContent = name;
  document.body.append(b);
  return b;
}

describe('useReturnFocus', () => {
  afterEach(() => {
    document.body.replaceChildren();
  });

  it('leaves the focus to Radix when the overlay has a trigger', () => {
    const { result } = renderHook(() => useReturnFocus(<button type="button">Open</button>));
    expect(result.current).toEqual({});
  });

  it('returns the focus to what had it when the overlay opened', () => {
    const opener = button('Opener');
    const other = button('Other');
    opener.focus();
    const { result } = renderHook(() => useReturnFocus(undefined));
    result.current.onOpenAutoFocus?.();
    other.focus();
    const close = new Event('focusout', { cancelable: true });
    result.current.onCloseAutoFocus?.(close);
    expect(close.defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(opener);
  });

  it('keeps Radix from moving the focus when the opener has gone', () => {
    const opener = button('Opener');
    opener.focus();
    const { result } = renderHook(() => useReturnFocus(undefined));
    result.current.onOpenAutoFocus?.();
    opener.remove();
    const close = new Event('focusout', { cancelable: true });
    result.current.onCloseAutoFocus?.(close);
    expect(close.defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(document.body);
  });
});
