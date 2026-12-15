import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Role, Schemas } from '../../api/client';
import { useChangeMembership } from '../../api/queries';
import { Button } from '../../ui/base';
import { DialogClose, Drawer, useToast } from '../../ui/overlay';
import { ErrorMessage } from '../../ui/messages';
import { displayName } from '../../ui/people';
import { AccessPicker } from './AccessPicker';
import { useMemberErrors } from './errors';
import { rolesFor } from './labels';
import styles from './Members.module.css';
import { FixedAccess, RoleField } from './RoleField';

type Lines = readonly Schemas['BusinessLine'][];

/**
 * A member's role and access, edited in a drawer. The page holds which member it shows; the drawer's
 * editor reads that member once, as it was when the drawer opened (R-5.1.3). While a change is on its
 * way the drawer stays open, so its outcome (a toast, or the refusal inline) is always seen.
 */
export function MemberDrawer({
  member,
  open,
  onOpenChange,
  myRole,
  lines,
}: {
  /** The member as read when the drawer was opened; kept while it closes. */
  member: Schemas['Member'] | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  myRole: Role;
  lines: Lines;
}) {
  const { t } = useTranslation('members');
  const formId = useId();
  // Held here, so the Save button shows it busy; each opening starts without the last error.
  const change = useChangeMembership();
  const name = member === null ? '' : displayName(member);
  return (
    <Drawer
      open={open && member !== null}
      onOpenChange={(next) => {
        // While the change is on its way it cannot be cancelled from here: closing would only hide
        // whether it was saved or refused (R-5.1.3), as Confirm does.
        if (change.isPending) return;
        change.reset();
        onOpenChange(next);
      }}
      title={t('edit.title', { name })}
      footer={
        <>
          <DialogClose>
            <Button disabled={change.isPending}>{t('common:cancel')}</Button>
          </DialogClose>
          <Button type="submit" form={formId} variant="primary" loading={change.isPending}>
            {t('common:save')}
          </Button>
        </>
      }
    >
      {member === null ? null : (
        <MemberEditor
          key={member.id}
          id={formId}
          member={member}
          name={name}
          myRole={myRole}
          lines={lines}
          change={change}
          onDone={() => {
            onOpenChange(false);
          }}
        />
      )}
    </Drawer>
  );
}

function MemberEditor({
  id,
  member,
  name,
  myRole,
  lines,
  change,
  onDone,
}: {
  id: string;
  member: Schemas['Member'];
  name: string;
  myRole: Role;
  lines: Lines;
  change: ReturnType<typeof useChangeMembership>;
  onDone: () => void;
}) {
  const { t } = useTranslation('members');
  const errors = useMemberErrors();
  const toast = useToast();
  // The member as read when the editor opened: a refetch of the list meanwhile must not change the
  // version sent (If-Match) or what counts as changed (R-5.1.3).
  const [read] = useState(member);
  const [role, setRole] = useState<Role>(read.role);
  const [access, setAccess] = useState(read.access);
  return (
    <form
      id={id}
      className={styles['form']}
      onSubmit={(e) => {
        e.preventDefault();
        change.mutate(
          { read, role, access },
          {
            onSuccess: (sent) => {
              // Only a change that was sent is confirmed; nothing changed closes quietly (R-5.1.3).
              if (sent) toast.success(t('edit.saved', { name }));
              onDone();
            },
          },
        );
      }}
    >
      <RoleField label={t('list.role')} value={role} offered={rolesFor(myRole)} onChange={setRole} />
      {role === 'member' ? (
        <AccessPicker value={access} onChange={setAccess} lines={lines} />
      ) : (
        <FixedAccess />
      )}
      {change.isError ? <ErrorMessage error={change.error} messages={errors} /> : null}
    </form>
  );
}
