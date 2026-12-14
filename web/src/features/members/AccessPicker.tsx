import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';

type Access = Schemas['Access'];

/**
 * A member's business-line access: all lines (including lines created later) or a chosen set
 * (docs/SPEC.md §2). The server checks what is chosen; this only offers the lines there are.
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
          disabled={lines.length === 0}
          onChange={() => {
            onChange({ allLines: false, businessLines: value.businessLines });
          }}
        />
        {t('access.chosen')}
      </label>
      {lines.length === 0 ? <p className="hint">{t('access.noLines')}</p> : null}
      {!value.allLines ? (
        <div className="lines">
          {lines.map((l) => (
            <label key={l.id}>
              <input
                type="checkbox"
                checked={value.businessLines.includes(l.id)}
                onChange={(e) => {
                  toggle(l.id, e.target.checked);
                }}
              />
              {l.name}
            </label>
          ))}
        </div>
      ) : null}
    </fieldset>
  );
}
