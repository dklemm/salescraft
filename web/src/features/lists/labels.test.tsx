// The lists' refusal messages (docs/SPEC.md R-3.11.1 to R-3.11.4): activity_type_label_taken names the
// clashing labels, which only "Log touch" knows (the channel's registered type), so the shared map leaves
// it out rather than show the message with its labels unfilled.
import { renderHook } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';

import { createI18n } from '../../i18n';
import { useListErrors } from './labels';

describe('useListErrors', () => {
  it('leaves the activity type clash to the dialog that can name its labels', () => {
    const i18n = createI18n('en-US');
    const { result } = renderHook(() => useListErrors(), {
      wrapper: ({ children }) => <I18nextProvider i18n={i18n}>{children}</I18nextProvider>,
    });
    expect(result.current).not.toHaveProperty('activity_type_label_taken');
    expect(Object.values(result.current).join('\n')).not.toMatch(/\{\{?\w+\}?\}/);
  });
});
