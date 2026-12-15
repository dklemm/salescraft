import { useTranslation } from 'react-i18next';

import type { Role } from '../../api/client';
import { FormField, Select } from '../../ui/base';
import { useLabels } from './labels';
import styles from './Members.module.css';

/**
 * The role to give, from the roles offered. A role held already but not offered (an owner's, to an
 * admin) is listed too, so the field shows what is there.
 */
export function RoleField({
  label,
  value,
  offered,
  onChange,
}: {
  label: string;
  value: Role;
  offered: readonly Role[];
  onChange: (role: Role) => void;
}) {
  const labels = useLabels();
  const roles = offered.includes(value) ? offered : [value, ...offered];
  return (
    <FormField label={label}>
      <Select
        value={value}
        onValueChange={(next) => {
          const role = roles.find((r) => r === next);
          if (role !== undefined) onChange(role);
        }}
        options={roles.map((r) => ({ value: r, label: labels.role(r) }))}
      />
    </FormField>
  );
}

/** The note shown instead of the business lines for owners and admins: they always have them all. */
export function FixedAccess() {
  const { t } = useTranslation('members');
  return <p className={styles['hint']}>{t('access.fixedForRole')}</p>;
}
