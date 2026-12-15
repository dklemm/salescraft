import { useTranslation } from 'react-i18next';

import { useBusinessLines } from '../../api/queries';
import { Button, Icon, LineBadge } from '../../ui/base';
import { Menu, MenuItem, MenuLabel, MenuRadioGroup, MenuRadioItem } from '../../ui/overlay';
import styles from './Shell.module.css';
import { ALL_LINES, useSelectedLine } from './selectedLine';

/**
 * The business-line switcher: "All lines" and every line the person may see, each with its colour's
 * dot beside its name (R-2.6, R-5.1.2, R-5.1.12).
 */
export function LineSwitcher() {
  const { t } = useTranslation('shell');
  const lines = useBusinessLines();
  const { line, select } = useSelectedLine();
  const current = lines.data?.find((l) => l.id === line);
  // The button's name starts with the text it shows (WCAG 2.5.3, label in name), then says what it is.
  const shown = current ? current.name : t('lineSwitcher.all');
  return (
    <Menu
      trigger={
        <Button
          variant="secondary"
          fullWidth
          className={styles['switcher']}
          aria-label={t('lineSwitcher.button', { line: shown })}
        >
          <span className={styles['switcherText']}>
            {current ? (
              <LineBadge colour={current.colour} variant="inline">
                {current.name}
              </LineBadge>
            ) : (
              shown
            )}
          </span>
          <Icon.ChevronDown size={14} aria-hidden="true" />
        </Button>
      }
    >
      <MenuLabel>{t('lineSwitcher.label')}</MenuLabel>
      <MenuRadioGroup value={current ? current.id : ALL_LINES} onValueChange={select}>
        <MenuRadioItem value={ALL_LINES}>{t('lineSwitcher.all')}</MenuRadioItem>
        {lines.data?.map((l) => (
          <MenuRadioItem key={l.id} value={l.id}>
            <LineBadge colour={l.colour} variant="inline">
              {l.name}
            </LineBadge>
          </MenuRadioItem>
        ))}
      </MenuRadioGroup>
      {lines.data?.length === 0 ? (
        <MenuItem disabled onSelect={() => undefined}>
          {t('lineSwitcher.none')}
        </MenuItem>
      ) : null}
    </Menu>
  );
}
