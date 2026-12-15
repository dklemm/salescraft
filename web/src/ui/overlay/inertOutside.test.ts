import { inertOutside } from './inertOutside';

function el(tag: string, attrs: Record<string, string> = {}): HTMLElement {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs)) node.setAttribute(name, value);
  document.body.append(node);
  return node;
}

afterEach(() => {
  document.body.replaceChildren();
});

describe('inertOutside', () => {
  it('makes every other top-level element inert, spares live regions and focus guards, and undoes only its own', () => {
    const page = el('div');
    const button = page.appendChild(document.createElement('button'));
    const toasts = el('ol', { 'aria-live': 'polite' });
    const guard = el('span', { 'data-radix-focus-guard': '', tabindex: '0' });
    const alreadyInert = el('div', { inert: '' });
    const portal = el('div');
    const layer = portal
      .appendChild(document.createElement('div'))
      .appendChild(document.createElement('div'));

    const undo = inertOutside(layer);
    expect(page).toHaveAttribute('inert');
    expect(button.closest('[inert]')).toBe(page);
    expect(toasts).not.toHaveAttribute('inert');
    expect(guard).not.toHaveAttribute('inert');
    expect(portal).not.toHaveAttribute('inert');

    undo();
    expect(page).not.toHaveAttribute('inert');
    // Marked by someone else (a layer below): theirs to take off.
    expect(alreadyInert).toHaveAttribute('inert');
  });

  it('keeps a toast region inside the page reachable, with its ancestors, and marks their siblings', () => {
    // The shell mounts the ToastProvider inside #root: Radix's viewport carries
    // data-radix-aria-hidden-exclude, and a live region may sit deep in the page too.
    const root = el('div', { id: 'root' });
    const shell = root.appendChild(document.createElement('div'));
    const main = shell.appendChild(document.createElement('main'));
    const button = main.appendChild(document.createElement('button'));
    const region = shell.appendChild(document.createElement('div'));
    region.setAttribute('data-radix-aria-hidden-exclude', '');
    const close = region
      .appendChild(document.createElement('ol'))
      .appendChild(document.createElement('button'));
    const status = main.appendChild(document.createElement('p'));
    status.setAttribute('aria-live', 'polite');
    const aside = el('aside');
    const layer = el('div');

    const undo = inertOutside(layer);
    for (const kept of [root, shell, main, region, close, status, layer]) {
      expect(kept.closest('[inert]')).toBeNull();
    }
    expect(button).toHaveAttribute('inert');
    expect(aside).toHaveAttribute('inert');

    undo();
    expect(document.querySelector('[inert]')).toBeNull();
  });

  it('leaves elements added after it opened alone (a submenu opened from the layer)', () => {
    const page = el('div');
    const layer = el('div');
    const undo = inertOutside(layer);
    const submenu = el('div');
    expect(page).toHaveAttribute('inert');
    expect(submenu).not.toHaveAttribute('inert');
    undo();
    expect(document.querySelector('[inert]')).toBeNull();
  });

  it('does nothing for a layer outside the document', () => {
    const page = el('div');
    const detached = document.createElement('div');
    inertOutside(detached)();
    expect(page).not.toHaveAttribute('inert');
  });
});
