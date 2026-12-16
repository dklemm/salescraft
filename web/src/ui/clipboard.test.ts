import userEvent from '@testing-library/user-event';
import { vi } from 'vitest';

import { copy } from './clipboard';

describe('copy', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('puts the text on the clipboard and says so', async () => {
    userEvent.setup();
    await expect(copy('the text')).resolves.toBe(true);
    await expect(navigator.clipboard.readText()).resolves.toBe('the text');
  });

  it('says false when the browser refuses, never throwing', async () => {
    userEvent.setup();
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
      new DOMException('denied', 'NotAllowedError'),
    );
    await expect(copy('the text')).resolves.toBe(false);
  });
});
