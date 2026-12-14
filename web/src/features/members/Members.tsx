import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me, Role, Schemas } from '../../api/client';
import {
  useAllBusinessLines,
  useChangeMembership,
  useInvites,
  useMembers,
  useRevokeInvite,
} from '../../api/queries';
import { formatDate } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { ErrorMessage, Notice } from '../../ui/messages';
import { displayName } from '../../ui/people';
import { AccessPicker } from './AccessPicker';
import { useMemberErrors } from './errors';
import { InviteForm } from './InviteForm';
import { rolesFor, useLabels } from './labels';

type Lines = readonly Schemas['BusinessLine'][];

/**
 * The members page: everyone sees who is on the team, with role and line access; owners and admins
 * also invite, change roles and access, and revoke open invitations (docs/SPEC.md §2).
 */
export function Members({ me }: { me: Me }) {
  const { t } = useTranslation('members');
  const admin = me.role === 'owner' || me.role === 'admin';
  const members = useMembers();
  // Archived lines too, to name them in a member's access; an invitation offers only lines in use.
  const lines = useAllBusinessLines();
  const known = lines.data ?? [];
  const inUse = known.filter((l) => l.archivedAt === undefined);
  return (
    <>
      <h1>{t('title')}</h1>
      {admin ? <InviteForm myRole={me.role} lines={inUse} /> : null}
      <section aria-labelledby="members-list" className="card">
        <h2 id="members-list">{t('list.title')}</h2>
        {members.isError ? <ErrorMessage error={members.error} /> : null}
        {members.isPending ? <p>{t('common:loading')}</p> : null}
        <ul className="rows">
          {members.data?.map((m) => (
            <MemberRow key={m.id} member={m} me={me} admin={admin} lines={known} />
          ))}
        </ul>
      </section>
      {admin ? <OpenInvites me={me} lines={known} /> : null}
    </>
  );
}

function MemberRow({
  member,
  me,
  admin,
  lines,
}: {
  member: Schemas['Member'];
  me: Me;
  admin: boolean;
  lines: Lines;
}) {
  const { t } = useTranslation('members');
  const labels = useLabels();
  const [editing, setEditing] = useState(false);
  const name = displayName(member);
  // Only an owner changes an owner (R-2.2).
  const editable = admin && (member.role !== 'owner' || me.role === 'owner');
  return (
    <li className="row">
      <div className="who">
        <strong>{name}</strong>
        {member.userId === me.user.id ? <span className="muted"> {t('list.you')}</span> : null}
        <div className="muted">{member.email}</div>
      </div>
      <div>
        <span className="label">{t('list.roleLabel')}</span> {labels.role(member.role)}
      </div>
      <div>
        <span className="label">{t('list.accessLabel')}</span> {labels.access(member.access, lines)}
      </div>
      {editable && !editing ? (
        <button
          type="button"
          aria-label={t('edit.label', { name })}
          onClick={() => {
            setEditing(true);
          }}
        >
          {t('edit.button')}
        </button>
      ) : null}
      {editing ? (
        <MemberEditor
          member={member}
          name={name}
          myRole={me.role}
          lines={lines}
          onDone={() => {
            setEditing(false);
          }}
        />
      ) : null}
    </li>
  );
}

function MemberEditor({
  member,
  name,
  myRole,
  lines,
  onDone,
}: {
  member: Schemas['Member'];
  name: string;
  myRole: Role;
  lines: Lines;
  onDone: () => void;
}) {
  const { t } = useTranslation('members');
  const labels = useLabels();
  const errors = useMemberErrors();
  const change = useChangeMembership();
  // The member as read when the editor opened: a refetch of the list meanwhile must not change the
  // version sent (If-Match) or what counts as changed (R-5.1.3).
  const [read] = useState(member);
  const [role, setRole] = useState<Role>(read.role);
  const [access, setAccess] = useState(read.access);
  const roles = rolesFor(myRole);
  return (
    <form
      className="editor"
      aria-label={t('edit.title', { name })}
      onSubmit={(e) => {
        e.preventDefault();
        change.mutate({ read, role, access }, { onSuccess: onDone });
      }}
    >
      <label>
        {t('list.role')}{' '}
        <select
          value={role}
          onChange={(e) => {
            setRole(e.target.value as Role);
          }}
        >
          {(roles.includes(read.role) ? roles : [read.role, ...roles]).map((r) => (
            <option key={r} value={r}>
              {labels.role(r)}
            </option>
          ))}
        </select>
      </label>
      {role === 'member' ? (
        <AccessPicker value={access} onChange={setAccess} lines={lines} />
      ) : (
        <p className="hint">{t('access.fixedForRole')}</p>
      )}
      {change.isError ? <ErrorMessage error={change.error} messages={errors} /> : null}
      <div className="actions">
        <button type="submit" className="primary" disabled={change.isPending}>
          {t('common:save')}
        </button>
        <button type="button" onClick={onDone}>
          {t('common:cancel')}
        </button>
      </div>
    </form>
  );
}

function OpenInvites({ me, lines }: { me: Me; lines: Lines }) {
  const { t } = useTranslation('members');
  const { locale } = useLocale();
  const labels = useLabels();
  const errors = useMemberErrors();
  const invites = useInvites();
  const revoke = useRevokeInvite();
  // When the page was opened: an invitation that expires while it is open is marked on the next visit.
  const [now] = useState(Date.now);
  return (
    <section aria-labelledby="open-invites" className="card">
      <h2 id="open-invites">{t('invites.title')}</h2>
      {invites.isError ? <ErrorMessage error={invites.error} /> : null}
      {invites.data?.length === 0 ? <p>{t('invites.empty')}</p> : null}
      {revoke.isError ? <ErrorMessage error={revoke.error} messages={errors} /> : null}
      {revoke.isSuccess ? <Notice>{t('invites.revoked', { email: revoke.variables.email })}</Notice> : null}
      <ul className="rows">
        {invites.data?.map((inv) => (
          <li className="row" key={inv.id}>
            <div className="who">
              <strong>{inv.email}</strong>
              <div className="muted">
                {Date.parse(inv.expiresAt) <= now
                  ? t('invites.expired')
                  : t('invites.expires', { date: formatDate(locale, inv.expiresAt) })}
              </div>
            </div>
            <div>
              <span className="label">{t('list.roleLabel')}</span> {labels.role(inv.role)}
            </div>
            <div>
              <span className="label">{t('list.accessLabel')}</span> {labels.access(inv.access, lines)}
            </div>
            {inv.role !== 'owner' || me.role === 'owner' ? (
              <button
                type="button"
                aria-label={t('invites.revokeLabel', { email: inv.email })}
                disabled={revoke.isPending}
                onClick={() => {
                  revoke.mutate(inv);
                }}
              >
                {t('invites.revoke')}
              </button>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  );
}
