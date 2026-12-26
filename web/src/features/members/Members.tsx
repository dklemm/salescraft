import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Me, Schemas } from '../../api/client';
import { useAllBusinessLines, useInvites, useMembers, useRevokeInvite } from '../../api/queries';
import { formatDate } from '../../i18n/format';
import { useLocale } from '../../i18n/useLocale';
import { Avatar, Badge, Button, FormField, Icon, IconButton, Textarea, type BadgeTone } from '../../ui/base';
import a11y from '../../ui/base/a11y.module.css';
import { EmptyState, PageHeader, Skeleton, Table, type Column } from '../../ui/data';
import { Confirm, Menu, MenuItem, MenuSeparator, useToast } from '../../ui/overlay';
import { ErrorMessage } from '../../ui/messages';
import { displayName, mayConfigure } from '../../ui/people';
import { useSignInMethods } from '../auth/api';
import { REASON_MAX, useBlocked, useRemoveMember, useUnblock, type Blocked } from './api';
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
 * also invite (a dialog), change roles and access (a drawer), remove a member (after a confirmation,
 * which in `oidc` mode says they will be blocked), let blocked people back in, and revoke open
 * invitations (after a confirmation) (docs/SPEC.md R-5.1.3).
 */
export function Members({ me }: { me: Me }) {
  const { t } = useTranslation('members');
  const admin = mayConfigure(me);
  const members = useMembers();
  // The provider's name while the workspace signs in with it: a removal then blocks (R-4.5.34).
  const methods = useSignInMethods();
  const provider = methods.data?.mode === 'oidc' ? (methods.data.oidc?.displayName ?? '') : undefined;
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
      {admin ? <BlockedPeople provider={provider} /> : null}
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
  // The same for the removal's confirmation; `removals` starts each one afresh.
  const [removing, setRemoving] = useState<Member | null>(null);
  const [removeOpen, setRemoveOpen] = useState(false);
  const [removals, setRemovals] = useState(0);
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
                {/* Leaving the workspace oneself is not offered here. */}
                {m.userId === me.user.id ? null : (
                  <>
                    <MenuSeparator />
                    <MenuItem
                      onSelect={() => {
                        setRemoving(m);
                        setRemovals((n) => n + 1);
                        setRemoveOpen(true);
                      }}
                    >
                      {t('remove.button')}
                    </MenuItem>
                  </>
                )}
              </Menu>
            ) : null,
        })}
      />
      {admin ? (
        <MemberDrawer member={editing} open={open} onOpenChange={setOpen} myRole={me.role} lines={lines} />
      ) : null}
      {admin && removing !== null ? (
        <RemoveMember key={removals} member={removing} open={removeOpen} onOpenChange={setRemoveOpen} />
      ) : null}
    </>
  );
}

/**
 * Removes a member after asking (R-2.4). In `oidc` mode the question says they will be blocked, and
 * takes an optional reason, kept with the block (R-4.5.34); a refusal stays in the confirmation.
 */
function RemoveMember({
  member,
  open,
  onOpenChange,
}: {
  member: Member;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('members');
  // Read afresh as the question opens: another owner may have just switched the mode. Until it is
  // read, the question can't state the outcome before OK (R-5.1.3, docs/SPEC.md §5.1), so OK waits.
  const methods = useSignInMethods({ fresh: true });
  const read = methods.isFetchedAfterMount && methods.isSuccess;
  const provider = read && methods.data.mode === 'oidc' ? (methods.data.oidc?.displayName ?? '') : undefined;
  const errors = useMemberErrors();
  const toast = useToast();
  const remove = useRemoveMember();
  const [reason, setReason] = useState('');
  const name = displayName(member);
  return (
    <Confirm
      open={open}
      onOpenChange={onOpenChange}
      title={t('remove.title', { name })}
      description={
        methods.isError ? undefined : !read ? (
          // Two lines, about the text's height, so the actions don't move when it lands.
          <>
            <span className={a11y['visuallyHidden']}>{t('common:loading')}</span>
            <Skeleton />
            <Skeleton width="threeQuarters" />
          </>
        ) : provider === undefined ? (
          t('remove.text')
        ) : (
          t('remove.textBlocks', { name, provider })
        )
      }
      confirmLabel={t('remove.action')}
      confirmDisabled={!read}
      onConfirm={() =>
        remove
          .mutateAsync({
            body: { membershipId: member.id, ...(reason.trim() !== '' && { reason }) },
            version: member.version,
          })
          .then((answer) => {
            toast.success(answer.blocked ? t('remove.doneBlocked', { name }) : t('remove.done', { name }));
          })
      }
    >
      {methods.isError ? <ErrorMessage error={methods.error} /> : null}
      {provider === undefined ? null : (
        <FormField label={t('remove.reason')} hint={t('remove.reasonHint')}>
          <Textarea
            name="reason"
            rows={2}
            maxLength={REASON_MAX}
            value={reason}
            onChange={(e) => {
              setReason(e.target.value);
            }}
          />
        </FormField>
      )}
      {remove.isError ? <ErrorMessage error={remove.error} messages={errors} /> : null}
    </Confirm>
  );
}

/**
 * The people blocked in the workspace (R-4.5.34), each with "Let back in". Shown while the workspace
 * signs in with its provider, and afterwards while anyone is still blocked.
 */
function BlockedPeople({ provider }: { provider: string | undefined }) {
  const { t } = useTranslation('members');
  const { locale } = useLocale();
  const blocked = useBlocked();
  const rows = blocked.data ?? [];
  // With passwords, blocks are only what was left from the provider's time: nothing to show without any.
  if (provider === undefined && rows.length === 0) return null;
  const columns: Column<Blocked>[] = [
    {
      key: 'person',
      header: t('blocked.person'),
      cell: (b) => (
        <span className={styles['person']}>
          <Avatar name={displayName(b.user)} size="sm" decorative />
          <span>
            {displayName(b.user)}
            <span className={styles['muted']}> {b.user.email}</span>
          </span>
        </span>
      ),
    },
    {
      key: 'by',
      header: t('blocked.by'),
      cell: (b) => (b.blockedBy === undefined ? t('blocked.bySystem') : displayName(b.blockedBy)),
    },
    { key: 'when', header: t('blocked.when'), cell: (b) => formatDate(locale, b.blockedAt) },
    // The remover's words: data, shown as text (CLAUDE.md "Agents are untrusted").
    { key: 'reason', header: t('blocked.reason'), cell: (b) => b.reason ?? '' },
  ];
  return (
    <section aria-labelledby="members-blocked" className={styles['section']}>
      <h2 id="members-blocked" className={styles['heading']}>
        {t('blocked.title')}
      </h2>
      <p className={styles['muted']}>{t('blocked.description')}</p>
      {blocked.isError ? <ErrorMessage error={blocked.error} /> : null}
      <Table
        caption={t('blocked.title')}
        columns={columns}
        rows={rows}
        rowKey={(b) => b.user.id}
        loading={blocked.isPending}
        skeletonRows={1}
        empty={<p className={styles['none']}>{t('blocked.empty')}</p>}
        rowActions={(b) => <LetBackIn blocked={b} />}
      />
    </section>
  );
}

/** Lifts one block, after asking; a refusal is said in the confirmation, which stays open. */
function LetBackIn({ blocked }: { blocked: Blocked }) {
  const { t } = useTranslation('members');
  const toast = useToast();
  const unblock = useUnblock();
  const name = displayName(blocked.user);
  return (
    <Confirm
      trigger={
        <Button size="sm" variant="ghost" aria-label={t('blocked.letBackInLabel', { name })}>
          {t('blocked.letBackIn')}
        </Button>
      }
      tone="primary"
      onOpenChange={() => {
        unblock.reset();
      }}
      title={t('blocked.confirmTitle', { name })}
      description={t('blocked.confirmText', { name })}
      confirmLabel={t('blocked.letBackIn')}
      onConfirm={() =>
        unblock.mutateAsync({ body: { userId: blocked.user.id } }).then(() => {
          toast.success(t('blocked.done', { name }));
        })
      }
    >
      {unblock.isError ? (
        <ErrorMessage error={unblock.error} messages={{ member_not_blocked: t('errors.notBlocked') }} />
      ) : null}
    </Confirm>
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
