// The people on a deal with their roles (docs/SPEC.md R-3.6.7, R-5.1.14): in the order they were added,
// each linked to their page, deleted ones marked; add a person with a role, change a role (the same
// deal.add_person) or remove them, each with the deal's version (If-Match).
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import { Link, pathOf } from '../../app/router';
import { Badge, Button, FormField, Select } from '../../ui/base';
import { ErrorMessage } from '../../ui/messages';
import { useToast } from '../../ui/overlay';
import { FormDialog, RowMenu, useDialog } from '../records/dialogs';
import { RecordPicker } from '../records/RecordPicker';
import { dealChanges, ROLES, type Deal, type Role } from './api';
import styles from './Deals.module.css';
import { useDealErrors, useDealLabels } from './labels';

type Participant = Deal['people'][number];

export function DealPeople({ deal, readOnly }: { deal: Deal; readOnly: boolean }) {
  const { t } = useTranslation('deals');
  const labels = useDealLabels();
  const toast = useToast();
  const errors = useDealErrors();
  const remove = useCommand('/v1/commands/deal.remove_person', dealChanges);
  const dialog = useDialog<Participant>();
  return (
    <section aria-labelledby="deal-people" className={styles['panel']}>
      <div className={styles['panelHead']}>
        <h2 id="deal-people" className={styles['panelTitle']}>
          {t('people.title')}
        </h2>
        {readOnly ? null : (
          <Button
            size="sm"
            onClick={() => {
              dialog.show(null);
            }}
          >
            {t('people.add')}
          </Button>
        )}
      </div>
      {deal.people.length === 0 ? <p className={styles['muted']}>{t('people.none')}</p> : null}
      <ul className={styles['list']}>
        {deal.people.map((p) => (
          <li key={p.personId} className={styles['item']}>
            <span className={styles['itemText']}>
              <Link to={pathOf('/people/:id', { id: p.personId })} className={styles['link']}>
                {p.name}
              </Link>
              <span className={styles['muted']}>{labels.role(p.role)}</span>
            </span>
            {p.deleted === true ? <Badge tone="warning">{t('people.deleted')}</Badge> : null}
            {readOnly ? null : (
              <RowMenu
                name={p.name}
                actions={[
                  {
                    label: t('people.changeRole'),
                    onSelect: () => {
                      dialog.show(p);
                    },
                  },
                  {
                    label: t('people.remove'),
                    disabled: remove.isPending,
                    onSelect: () => {
                      remove.mutate(
                        { body: { dealId: deal.id, personId: p.personId }, version: deal.version },
                        {
                          onSuccess: () => {
                            toast.success(t('people.removed', { name: p.name }));
                          },
                        },
                      );
                    },
                  },
                ]}
              />
            )}
          </li>
        ))}
      </ul>
      {remove.error === null ? null : <ErrorMessage error={remove.error} messages={errors} />}
      {dialog.session === 0 ? null : (
        <PersonDialog
          key={dialog.session}
          deal={deal}
          participant={dialog.target}
          open={dialog.open}
          onOpenChange={dialog.setOpen}
        />
      )}
    </section>
  );
}

/** Adds a person with a role, or changes the role of one on the deal. */
function PersonDialog({
  deal,
  participant,
  open,
  onOpenChange,
}: {
  deal: Deal;
  participant: Participant | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('deals');
  const labels = useDealLabels();
  const toast = useToast();
  const errors = useDealErrors();
  const add = useCommand('/v1/commands/deal.add_person', dealChanges);
  const [person, setPerson] = useState<string | null>(participant?.personId ?? null);
  const [role, setRole] = useState<Role>(participant?.role ?? 'other');
  const [tried, setTried] = useState(false);
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={participant === null ? t('people.addTitle') : t('people.roleTitle', { name: participant.name })}
      submitLabel={participant === null ? t('people.addSubmit') : t('common:save')}
      busy={add.isPending}
      error={add.error}
      errors={errors}
      onSubmit={() => {
        setTried(true);
        if (person === null) return;
        if (role === participant?.role) {
          onOpenChange(false);
          return;
        }
        add.mutate(
          { body: { dealId: deal.id, personId: person, role }, version: deal.version },
          {
            onSuccess: () => {
              toast.success(participant === null ? t('people.added') : t('people.roleSaved'));
              onOpenChange(false);
            },
          },
        );
      }}
    >
      {participant === null ? (
        <>
          <RecordPicker
            kind="person"
            label={t('people.person')}
            value={person}
            onChange={setPerson}
            required
          />
          {tried && person === null ? (
            <p role="alert" className="error">
              {t('people.personRequired')}
            </p>
          ) : null}
        </>
      ) : null}
      <FormField label={t('people.role')}>
        <Select
          value={role}
          options={ROLES.map((r) => ({ value: r, label: labels.role(r) }))}
          onValueChange={(next) => {
            setRole(ROLES.find((r) => r === next) ?? 'other');
          }}
        />
      </FormField>
    </FormDialog>
  );
}
