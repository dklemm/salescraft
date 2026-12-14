import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';

type Access = Schemas['Access'];

/**
 * A member's business-line access: all lines (including lines created later) or a chosen set
 * (docs/SPEC.md §2). The server checks what is chosen; this only offers the lines there are. lines may
 * hold archived lines: one the access held when the picker opened is shown, marked archived, so it can
 * be unticked, but an archived line is never offered to grant (assumed 2026-12-14, not confirmed;
 * docs/assumptions/crm-core.md, review finding web#1).
 */
export function AccessPicker({
  value,
  onChange,
  lines,
}: {
  value: Access;
  onChange: (access: Access) => void;
  lines: readonly Schemas['BusinessLine'][];
}) {
  const { t } = useTranslation('members');
  const name = useId();
  // The access as the picker opened: an archived line stays listed after it is unticked.
  const [held] = useState(() => new Set(value.businessLines));
  const shown = lines.filter((l) => l.archivedAt === undefined || held.has(l.id));
  const toggle = (id: string, on: boolean) => {
    const chosen = value.businessLines.filter((l) => l !== id);
    onChange({ allLines: false, businessLines: on ? [...chosen, id] : chosen });
  };
  return (
    <fieldset className="access">
      <legend>{t('access.legend')}</legend>
      <label>
        <input
          type="radio"
          name={name}
          checked={value.allLines}
          onChange={() => {
            onChange({ allLines: true, businessLines: [] });
          }}
        />
        {t('access.all')}
      </label>
      <label>
        <input
          type="radio"
          name={name}
          checked={!value.allLines}
          disabled={shown.length === 0}
          onChange={() => {
            onChange({ allLines: false, businessLines: value.businessLines });
          }}
        />
        {t('access.chosen')}
      </label>
      {shown.length === 0 ? <p className="hint">{t('access.noLines')}</p> : null}
      {!value.allLines ? (
        <div className="lines">
          {shown.map((l) => (
            <label key={l.id}>
              <input
                type="checkbox"
                checked={value.businessLines.includes(l.id)}
                onChange={(e) => {
                  toggle(l.id, e.target.checked);
                }}
              />
              {l.archivedAt === undefined ? l.name : t('access.archivedLine', { name: l.name })}
            </label>
          ))}
        </div>
      ) : null}
    </fieldset>
  );
}
