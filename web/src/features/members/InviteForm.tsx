import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Role, Schemas } from '../../api/client';
import { useInvite } from '../../api/queries';
import { Field } from '../../ui/Field';
import { ErrorMessage, Notice } from '../../ui/messages';
import { AccessPicker } from './AccessPicker';
import { rolesFor, useLabels } from './labels';
import { useMemberErrors } from './errors';

const allLines: Schemas['Access'] = { allLines: true, businessLines: [] };

/** Invite someone with a role and their business lines: all, or chosen ones (R-4.5.10). */
export function InviteForm({ myRole, lines }: { myRole: Role; lines: readonly Schemas['BusinessLine'][] }) {
  const { t } = useTranslation('members');
  const labels = useLabels();
  const errors = useMemberErrors();
  const invite = useInvite();
  const roleId = useId();
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<Role>('member');
  const [access, setAccess] = useState(allLines);
  return (
    <section aria-labelledby={`${roleId}-title`} className="card">
      <h2 id={`${roleId}-title`}>{t('invite.title')}</h2>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          const all = role !== 'member' || access.allLines;
          invite.mutate(
            { email, role, allLines: all, ...(all ? {} : { businessLines: access.businessLines }) },
            {
              onSuccess: () => {
                setEmail('');
                setRole('member');
                setAccess(allLines);
              },
            },
          );
        }}
      >
        <Field
          label={t('invite.email')}
          type="email"
          name="email"
          autoComplete="off"
          required
          value={email}
          onChange={(e) => {
            setEmail(e.target.value);
          }}
        />
        <div className="field">
          <label htmlFor={roleId}>{t('invite.role')}</label>
          <select
            id={roleId}
            value={role}
            onChange={(e) => {
              setRole(e.target.value as Role);
            }}
          >
            {rolesFor(myRole).map((r) => (
              <option key={r} value={r}>
                {labels.role(r)}
              </option>
            ))}
          </select>
        </div>
        {role === 'member' ? (
          <AccessPicker value={access} onChange={setAccess} lines={lines} />
        ) : (
          <p className="hint">{t('access.fixedForRole')}</p>
        )}
        {invite.isError ? (
          <ErrorMessage
            error={invite.error}
            messages={{
              ...errors,
              already_member: t('invite.alreadyMember', { email: invite.variables.email }),
            }}
          />
        ) : null}
        {invite.isSuccess ? <Notice>{t('invite.sent', { email: invite.variables.email })}</Notice> : null}
        <button type="submit" className="primary" disabled={invite.isPending}>
          {t('invite.submit')}
        </button>
      </form>
    </section>
  );
}
