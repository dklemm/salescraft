import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import { useBusinessLines } from '../../api/queries';
import { useRouter } from '../../app/router';
import { languageName } from '../../i18n/format';
import { LOCALES } from '../../i18n/locales';
import { useRegisterCommands, type CommandItem } from '../../ui/command';
import { setTheme, THEMES } from '../../ui/theme/theme';
import { useAccount } from './account';
import { hasRoute } from '../../app/routes';
import type { Me } from '../../api/client';
import { mayConfigure } from '../../ui/people';
import { AGENTS_PATH } from '../agents/api';
import { OUTREACH_PATH } from '../outreach/api';
import { visibleNav } from './nav';
import { ALL_LINES, useSelectedLine } from './selectedLine';

/**
 * The shell's commands in the palette (R-5.1.5): go to each page (`g` then its letter), switch the
 * business line, the theme or the language, and sign out. Renders nothing.
 */
export function ShellCommands({ me }: { me: Me }) {
  const { t } = useTranslation('shell');
  const { navigate } = useRouter();
  const { select } = useSelectedLine();
  const lines = useBusinessLines();
  const { changeLanguage, signOut } = useAccount();

  const pages = useMemo<CommandItem[]>(
    () => [
      ...visibleNav(me.role, hasRoute).map((page) => {
        const Glyph = page.icon;
        return {
          id: page.to,
          label: t('commands.goTo', { page: t(page.label) }),
          shortcut: ['g', page.key],
          icon: <Glyph size={16} />,
          run: () => {
            navigate(page.to);
          },
        };
      }),
      // Settings › Agents, for those who manage agents (R-5.1.23): a page of the settings without a
      // letter of its own.
      ...(mayConfigure(me) && hasRoute(AGENTS_PATH)
        ? [
            {
              id: AGENTS_PATH,
              label: t('commands.goTo', { page: t('commands.agents') }),
              run: () => {
                navigate(AGENTS_PATH);
              },
            },
          ]
        : []),
      // Settings › Outreach, for those who set the outreach rules (R-5.1.25): likewise without a letter.
      ...(mayConfigure(me) && hasRoute(OUTREACH_PATH)
        ? [
            {
              id: OUTREACH_PATH,
              label: t('commands.goTo', { page: t('commands.outreach') }),
              run: () => {
                navigate(OUTREACH_PATH);
              },
            },
          ]
        : []),
    ],
    [t, navigate, me],
  );
  useRegisterCommands(t('commands.pages'), pages);

  const lineCommands = useMemo<CommandItem[]>(
    () => [
      {
        id: ALL_LINES,
        label: t('commands.showAll'),
        keywords: [t('lineSwitcher.all')],
        run: () => {
          select(ALL_LINES);
        },
      },
      ...(lines.data ?? []).map((l) => ({
        id: l.id,
        label: t('commands.showLine', { line: l.name }),
        keywords: [t('lineSwitcher.label')],
        run: () => {
          select(l.id);
        },
      })),
    ],
    [t, lines.data, select],
  );
  useRegisterCommands(t('lineSwitcher.label'), lineCommands);

  const themeCommands = useMemo<CommandItem[]>(
    () =>
      THEMES.map((theme) => ({
        id: theme,
        label: t(`commands.theme.${theme}`),
        keywords: [t('userMenu.theme')],
        run: () => {
          setTheme(theme);
        },
      })),
    [t],
  );
  useRegisterCommands(t('userMenu.theme'), themeCommands);

  const languageCommands = useMemo<CommandItem[]>(
    () =>
      LOCALES.map((locale) => ({
        id: locale,
        label: t('commands.language', { language: languageName(locale) }),
        keywords: [t('userMenu.language')],
        run: () => {
          changeLanguage(locale);
        },
      })),
    [t, changeLanguage],
  );
  useRegisterCommands(t('userMenu.language'), languageCommands);

  const accountCommands = useMemo<CommandItem[]>(
    () => [{ id: 'sign-out', label: t('userMenu.logout'), run: signOut }],
    [t, signOut],
  );
  useRegisterCommands(t('commands.account'), accountCommands);

  return null;
}
