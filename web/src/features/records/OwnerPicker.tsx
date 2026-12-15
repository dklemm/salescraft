import { useTranslation } from 'react-i18next';

import type { Schemas } from '../../api/client';
import { useMembers } from '../../api/queries';
import { FormField, Select } from '../../ui/base';
import { displayName } from '../../ui/people';

/** The Select value for "nobody": option values may not be empty. */
export const NO_OWNER = '-';

/**
 * Whether a member may own a record of the line (docs/SPEC.md §3.6 Q7, docs/assumptions/crm-core.md#a7):
 * one with all lines, or with this one. A record in no line (a person, an organisation) may be owned
 * by any member.
 */
export function mayOwn(member: Schemas['Member'], line: string | undefined): boolean {
  return line === undefined || member.access.allLines || member.access.businessLines.includes(line);
}

interface OwnerPickerProps {
  label: string;
  /** The owner's user id, or null for none. */
  value: string | null;
  onChange: (userId: string | null) => void;
  /** The record's business line: only members who may work in it are offered. */
  line?: string | undefined;
  /** An owner is required: "Nobody" is not offered. */
  required?: boolean;
  disabled?: boolean;
  hint?: string | undefined;
}

/**
 * The owner of a record (or the assignee of an activity): a member, never an agent in v0.1, with access
 * to the record's line. The server decides (`422 owner_no_line_access`); this offers only who may.
 * A current owner who no longer may is still shown, so the choice is not silently changed.
 */
export function OwnerPicker({
  label,
  value,
  onChange,
  line,
  required = false,
  disabled,
  hint,
}: OwnerPickerProps) {
  const { t } = useTranslation('common');
  const members = useMembers();
  const offered = (members.data ?? []).filter((m) => mayOwn(m, line) || m.userId === value);
  const options = [
    ...(required ? [] : [{ value: NO_OWNER, label: t('records.owner.none') }]),
    ...offered.map((m) => ({ value: m.userId, label: displayName(m) })),
  ];
  return (
    <FormField label={label} hint={hint}>
      <Select
        options={options}
        value={value ?? (required ? '' : NO_OWNER)}
        placeholder={t('records.owner.choose')}
        disabled={disabled === true || members.isPending}
        onValueChange={(next) => {
          onChange(next === NO_OWNER ? null : next);
        }}
      />
    </FormField>
  );
}
