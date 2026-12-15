import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Role, Schemas } from '../../api/client';
import { useInvite } from '../../api/queries';
import { Button, FormField, TextInput } from '../../ui/base';
import { Dialog, DialogClose, useToast } from '../../ui/overlay';
import { ErrorMessage } from '../../ui/messages';
import { AccessPicker } from './AccessPicker';
import { useMemberErrors } from './errors';
import { rolesFor } from './labels';
import styles from './Members.module.css';
import { FixedAccess, RoleField } from './RoleField';

const allLines: Schemas['Access'] = { allLines: true, businessLines: [] };

/**
 * Invite someone with a role and their business lines: all, or chosen ones (R-4.5.10), in a dialog the
 * page opens. A sent invitation closes it and says so in a toast; a refusal stays inline in the dialog.
 * While the invitation is on its way the dialog stays open. The form lives only while the dialog is open, so each opening starts empty.
 */
export function InviteDialog({
  open,
  onOpenChange,
  myRole,
  lines,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  myRole: Role;
  lines: readonly Schemas['BusinessLine'][];
}) {
  const { t } = useTranslation('members');
  const formId = useId();
  // Held here, not in the form, so the button shows it busy; a new opening starts without the last error.
  const invite = useInvite();
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        // While the invitation is on its way it cannot be cancelled from here: the email may already be
        // going out, and closing would only hide whether it was sent or refused (R-5.1.3), as Confirm does.
        if (invite.isPending) return;
        invite.reset();
        onOpenChange(next);
      }}
      title={t('invite.title')}
      description={t('invite.description')}
      footer={
        <>
          <DialogClose>
            <Button disabled={invite.isPending}>{t('common:cancel')}</Button>
          </DialogClose>
          <Button type="submit" form={formId} variant="primary" loading={invite.isPending}>
            {t('invite.submit')}
          </Button>
        </>
      }
    >
      <InviteForm
        id={formId}
        myRole={myRole}
        lines={lines}
        invite={invite}
        onSent={() => {
          invite.reset();
          onOpenChange(false);
        }}
      />
    </Dialog>
  );
}

function InviteForm({
  id,
  myRole,
  lines,
  invite,
  onSent,
}: {
  id: string;
  myRole: Role;
  lines: readonly Schemas['BusinessLine'][];
  invite: ReturnType<typeof useInvite>;
  onSent: () => void;
}) {
  const { t } = useTranslation('members');
  const errors = useMemberErrors();
  const toast = useToast();
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<Role>('member');
  const [access, setAccess] = useState(allLines);
  return (
    <form
      id={id}
      className={styles['form']}
      onSubmit={(e) => {
        e.preventDefault();
        const all = role !== 'member' || access.allLines;
        invite.mutate(
          { email, role, allLines: all, ...(all ? {} : { businessLines: access.businessLines }) },
          {
            onSuccess: () => {
              toast.success(t('invite.sent', { email }));
              onSent();
            },
          },
        );
      }}
    >
      <FormField label={t('invite.email')}>
        <TextInput
          type="email"
          name="email"
          autoComplete="off"
          required
          value={email}
          onChange={(e) => {
            setEmail(e.target.value);
          }}
        />
      </FormField>
      <RoleField label={t('invite.role')} value={role} offered={rolesFor(myRole)} onChange={setRole} />
      {role === 'member' ? (
        <AccessPicker value={access} onChange={setAccess} lines={lines} />
      ) : (
        <FixedAccess />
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
    </form>
  );
}
