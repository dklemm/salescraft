import * as Menu from '@radix-ui/react-dropdown-menu';
import { useTranslation } from 'react-i18next';

import { useBusinessLines } from '../../api/queries';
import { ALL_LINES, useSelectedLine } from './selectedLine';

/** The business-line switcher: "All lines" and every line the person may see (R-2.6). */
export function LineSwitcher() {
  const { t } = useTranslation('shell');
  const lines = useBusinessLines();
  const { line, select } = useSelectedLine();
  const current = lines.data?.find((l) => l.id === line);
  return (
    <Menu.Root modal={false}>
      <Menu.Trigger className="menu-trigger" aria-label={t('lineSwitcher.label')}>
        {current ? current.name : t('lineSwitcher.all')}
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Content className="menu" align="start" sideOffset={4}>
          <Menu.Label className="menu-label">{t('lineSwitcher.label')}</Menu.Label>
          <Menu.RadioGroup value={current ? current.id : ALL_LINES} onValueChange={select}>
            <Menu.RadioItem className="menu-item" value={ALL_LINES}>
              {t('lineSwitcher.all')}
            </Menu.RadioItem>
            {lines.data?.map((l) => (
              <Menu.RadioItem className="menu-item" key={l.id} value={l.id}>
                {l.name}
              </Menu.RadioItem>
            ))}
          </Menu.RadioGroup>
          {lines.data?.length === 0 ? (
            <Menu.Item className="menu-item" disabled>
              {t('lineSwitcher.none')}
            </Menu.Item>
          ) : null}
        </Menu.Content>
      </Menu.Portal>
    </Menu.Root>
  );
}
