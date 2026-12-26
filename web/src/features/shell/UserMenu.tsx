import { useTranslation } from 'react-i18next';

import type { Me } from '../../api/client';
import { languageName } from '../../i18n/format';
import { isLocale, LOCALES } from '../../i18n/locales';
import { useLocale } from '../../i18n/useLocale';
import { Avatar, Button } from '../../ui/base';
import a11y from '../../ui/base/a11y.module.css';
import {
  Menu,
  MenuItem,
  MenuLabel,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  MenuSub,
} from '../../ui/overlay';
import { displayName } from '../../ui/people';
import { parseTheme, THEMES, useTheme } from '../../ui/theme/theme';
import { useSignInMethods } from '../auth/api';
import { useAccount } from './account';
import styles from './Shell.module.css';

/**
 * The user menu at the foot of the sidebar: who is signed in, the language (their own setting), the
 * theme (this browser's, R-5.1.4), linking their identity at the workspace's provider (in `password`
 * mode once there is one, R-4.5.27) and signing out.
 */
export function UserMenu({ me }: { me: Me }) {
  const { t } = useTranslation('shell');
  const { locale } = useLocale();
  const [theme, setTheme] = useTheme();
  const { changeLanguage, signOut, linkProvider } = useAccount();
  const methods = useSignInMethods();
  const provider = methods.data?.mode === 'password' ? methods.data.oidc?.displayName : undefined;
  const name = displayName(me.user);
  return (
    <Menu
      side="top"
      trigger={
        // Named by its content, which starts with the name it shows, then says what it is (WCAG 2.5.3,
        // label in name). Not an aria-label: axe would count the avatar's initials as its visible text.
        <Button variant="ghost" fullWidth className={styles['account']}>
          <Avatar name={name} size="sm" decorative />
          <span className={styles['accountName']} aria-hidden="true">
            {name}
          </span>
          <span className={a11y['visuallyHidden']}>{t('userMenu.button', { name })}</span>
        </Button>
      }
    >
      <MenuLabel>{me.user.email}</MenuLabel>
      <MenuSub label={t('userMenu.language')}>
        <MenuRadioGroup
          value={locale}
          onValueChange={(value) => {
            if (isLocale(value)) changeLanguage(value);
          }}
        >
          {LOCALES.map((l) => (
            <MenuRadioItem key={l} value={l} lang={l}>
              {languageName(l)}
            </MenuRadioItem>
          ))}
        </MenuRadioGroup>
      </MenuSub>
      <MenuSub label={t('userMenu.theme')}>
        <MenuRadioGroup
          value={theme}
          onValueChange={(value) => {
            setTheme(parseTheme(value));
          }}
        >
          {THEMES.map((th) => (
            <MenuRadioItem key={th} value={th}>
              {t(`theme.${th}`)}
            </MenuRadioItem>
          ))}
        </MenuRadioGroup>
      </MenuSub>
      <MenuSeparator />
      {provider === undefined ? null : (
        <MenuItem onSelect={linkProvider}>{t('userMenu.link', { name: provider })}</MenuItem>
      )}
      <MenuItem onSelect={signOut}>{t('userMenu.logout')}</MenuItem>
    </Menu>
  );
}
