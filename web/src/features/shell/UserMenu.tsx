import * as Menu from '@radix-ui/react-dropdown-menu';
import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { useLogout, useSetLocale } from '../../api/queries';
import { useRouter } from '../../app/router';
import { languageName } from '../../i18n/format';
import { isLocale, LOCALES } from '../../i18n/locales';
import { useLocale } from '../../i18n/useLocale';
import { ErrorMessage } from '../../ui/messages';
import { displayName } from '../../ui/people';

/** The user menu: who is signed in, the language (their own setting), and signing out. */
export function UserMenu({ me }: { me: Me }) {
  const { t } = useTranslation('shell');
  const { locale, setLocale } = useLocale();
  const { navigate } = useRouter();
  const saveLocale = useSetLocale();
  const logout = useLogout();
  return (
    <>
      <Menu.Root modal={false}>
        <Menu.Trigger className="menu-trigger" aria-label={t('userMenu.label')}>
          {displayName(me.user)}
        </Menu.Trigger>
        <Menu.Portal>
          <Menu.Content className="menu" align="end" sideOffset={4}>
            <Menu.Label className="menu-label">{me.user.email}</Menu.Label>
            <Menu.Sub>
              <Menu.SubTrigger className="menu-item">{t('userMenu.language')}</Menu.SubTrigger>
              <Menu.Portal>
                <Menu.SubContent className="menu" sideOffset={4}>
                  <Menu.RadioGroup
                    value={locale}
                    onValueChange={(value) => {
                      if (!isLocale(value)) return;
                      setLocale(value);
                      saveLocale.mutate({ locale: value });
                    }}
                  >
                    {LOCALES.map((l) => (
                      <Menu.RadioItem className="menu-item" key={l} value={l} lang={l}>
                        {languageName(l)}
                      </Menu.RadioItem>
                    ))}
                  </Menu.RadioGroup>
                </Menu.SubContent>
              </Menu.Portal>
            </Menu.Sub>
            <Menu.Separator className="menu-separator" />
            <Menu.Item
              className="menu-item"
              onSelect={() => {
                logout.mutate(undefined, {
                  onSuccess: () => {
                    navigate('/login', { replace: true });
                  },
                });
              }}
            >
              {t('userMenu.logout')}
            </Menu.Item>
          </Menu.Content>
        </Menu.Portal>
      </Menu.Root>
      {saveLocale.isError ? <ErrorMessage error={saveLocale.error} /> : null}
      {logout.isError ? <ErrorMessage error={logout.error} /> : null}
    </>
  );
}
