import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me, Schemas } from '../../api/client';
import { useAllBusinessLines, useInvites, useMembers, useRevokeInvite } from '../../api/queries';
import { formatDate } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Avatar, Badge, Button, Icon, IconButton, type BadgeTone } from '../../ui/base';
import { EmptyState, PageHeader, Table, type Column } from '../../ui/data';
import { Confirm, Menu, MenuItem, useToast } from '../../ui/overlay';
import { ErrorMessage } from '../../ui/messages';
import { displayName } from '../../ui/people';
import { useMemberErrors } from './errors';
import { InviteDialog } from './InviteDialog';
import { useLabels } from './labels';
import { MemberDrawer } from './MemberDrawer';
import styles from './Members.module.css';

type Lines = readonly Schemas['BusinessLine'][];
type Member = Schemas['Member'];
type Invite = Schemas['Invite'];

const roleTone: Record<Member['role'], BadgeTone> = { owner: 'accent', admin: 'neutral', member: 'neutral' };

/**
 * The members page: everyone sees who is on the team, with role and line access; owners and admins
 * also invite (a dialog), change roles and access (a drawer), and revoke open invitations (after a
 * confirmation) (docs/SPEC.md R-5.1.3).
 */
export function Members({ me }: { me: Me }) {
  const { t } = useTranslation('members');
  const admin = me.role === 'owner' || me.role === 'admin';
  const members = useMembers();
  // Archived lines too, to name them in a member's access; an invitation offers only lines in use.
  const lines = useAllBusinessLines();
  const known = lines.data ?? [];
  const inUse = known.filter((l) => l.archivedAt === undefined);
  const [inviting, setInviting] = useState(false);
  const openInvite = () => {
    setInviting(true);
  };
  const alone = members.data?.length === 1 && members.data[0]?.userId === me.user.id;
  return (
    <>
      <PageHeader
        title={t('title')}
        description={t('description')}
        actions={
          admin ? (
            <Button variant="primary" onClick={openInvite}>
              {t('invite.open')}
            </Button>
          ) : undefined
        }
      />
      <section aria-labelledby="members-team" className={styles['section']}>
        <h2 id="members-team" className={styles['heading']}>
          {t('list.title')}
        </h2>
        {members.isError ? <ErrorMessage error={members.error} /> : null}
        <MemberTable
          members={members.data ?? []}
          loading={members.isPending}
          me={me}
          admin={admin}
          lines={known}
        />
        {admin && alone ? (
          <EmptyState
            className={styles['alone']}
            headingLevel={3}
            icon={Icon.User}
            title={t('list.alone.title')}
            description={t('list.alone.text')}
            action={
              <Button variant="primary" onClick={openInvite}>
                {t('invite.open')}
              </Button>
            }
          />
        ) : null}
      </section>
      {admin ? <OpenInvites me={me} lines={known} /> : null}
      {admin ? (
        <InviteDialog open={inviting} onOpenChange={setInviting} myRole={me.role} lines={inUse} />
      ) : null}
    </>
  );
}

function MemberTable({
  members,
  loading,
  me,
  admin,
  lines,
}: {
  members: readonly Member[];
  loading: boolean;
  me: Me;
  admin: boolean;
  lines: Lines;
}) {
  const { t } = useTranslation('members');
  const labels = useLabels();
  // Which member the drawer shows; kept while it closes, so its content does not vanish mid-animation.
  const [editing, setEditing] = useState<Member | null>(null);
  const [open, setOpen] = useState(false);
  // Only an owner changes an owner (R-2.2).
  const editable = (m: Member) => admin && (m.role !== 'owner' || me.role === 'owner');
  const columns: Column<Member>[] = [
    {
      key: 'name',
      header: t('list.name'),
      cell: (m) => (
        <span className={styles['person']}>
          <Avatar name={displayName(m)} size="sm" decorative />
          <span>
            {displayName(m)}
            {m.userId === me.user.id ? <span className={styles['muted']}> {t('list.you')}</span> : null}
          </span>
        </span>
      ),
    },
    { key: 'email', header: t('list.email'), cell: (m) => m.email },
    {
      key: 'role',
      header: t('list.role'),
      cell: (m) => <Badge tone={roleTone[m.role]}>{labels.role(m.role)}</Badge>,
    },
    { key: 'lines', header: t('list.access'), cell: (m) => labels.access(m.access, lines) },
  ];
  return (
    <>
      <Table
        caption={t('list.title')}
        columns={columns}
        rows={members}
        rowKey={(m) => m.id}
        loading={loading}
        {...(admin && {
          rowActions: (m: Member) =>
            editable(m) ? (
              <Menu
                align="end"
                trigger={
                  <IconButton
                    size="sm"
                    variant="ghost"
                    label={t('list.actions', { name: displayName(m) })}
                    icon={<Icon.Ellipsis size={16} />}
                  />
                }
              >
                <MenuItem
                  onSelect={() => {
                    setEditing(m);
                    setOpen(true);
                  }}
                >
                  {t('edit.button')}
                </MenuItem>
              </Menu>
            ) : null,
        })}
      />
      {admin ? (
        <MemberDrawer member={editing} open={open} onOpenChange={setOpen} myRole={me.role} lines={lines} />
      ) : null}
    </>
  );
}

function OpenInvites({ me, lines }: { me: Me; lines: Lines }) {
  const { t } = useTranslation('members');
  const { locale } = useLocale();
  const labels = useLabels();
  const invites = useInvites();
  // When the page was opened: an invitation that expires while it is open is marked on the next visit.
  const [now] = useState(Date.now);
  const columns: Column<Invite>[] = [
    { key: 'email', header: t('list.email'), cell: (inv) => inv.email },
    {
      key: 'role',
      header: t('list.role'),
      cell: (inv) => <Badge tone={roleTone[inv.role]}>{labels.role(inv.role)}</Badge>,
    },
    { key: 'lines', header: t('list.access'), cell: (inv) => labels.access(inv.access, lines) },
    {
      key: 'expires',
      header: t('invites.expiresColumn'),
      cell: (inv) =>
        Date.parse(inv.expiresAt) <= now ? (
          <Badge tone="warning">{t('invites.expired')}</Badge>
        ) : (
          formatDate(locale, inv.expiresAt)
        ),
    },
  ];
  return (
    <section aria-labelledby="members-invites" className={styles['section']}>
      <h2 id="members-invites" className={styles['heading']}>
        {t('invites.title')}
      </h2>
      {invites.isError ? <ErrorMessage error={invites.error} /> : null}
      <Table
        caption={t('invites.title')}
        columns={columns}
        rows={invites.data ?? []}
        rowKey={(inv) => inv.id}
        loading={invites.isPending}
        skeletonRows={2}
        empty={<p className={styles['none']}>{t('invites.empty')}</p>}
        // Only an owner revokes an owner's invitation (R-2.2).
        rowActions={(inv) =>
          inv.role !== 'owner' || me.role === 'owner' ? <RevokeInvite invite={inv} /> : null
        }
      />
    </section>
  );
}

/** Revokes one invitation, after asking; a refusal is said in the confirmation, which stays open. */
function RevokeInvite({ invite }: { invite: Invite }) {
  const { t } = useTranslation('members');
  const errors = useMemberErrors();
  const toast = useToast();
  const revoke = useRevokeInvite();
  return (
    <Confirm
      trigger={
        <Button size="sm" variant="ghost" aria-label={t('invites.revokeLabel', { email: invite.email })}>
          {t('invites.revoke')}
        </Button>
      }
      onOpenChange={() => {
        revoke.reset();
      }}
      title={t('invites.confirmTitle', { email: invite.email })}
      description={t('invites.confirmText')}
      confirmLabel={t('invites.confirmAction')}
      onConfirm={() =>
        revoke.mutateAsync(invite).then(() => {
          toast.success(t('invites.revoked', { email: invite.email }));
        })
      }
    >
      {revoke.isError ? <ErrorMessage error={revoke.error} messages={errors} /> : null}
    </Confirm>
  );
}
