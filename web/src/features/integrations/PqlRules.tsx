import { useTranslation } from 'react-i18next';

import { useCommand } from '../../api/catalogue';
import type { Schemas } from '../../api/client';
import { Badge, Button } from '../../ui/base';
import { EmptyState, Table, type Column } from '../../ui/data';
import { ErrorMessage } from '../../ui/messages';
import { Confirm, useToast } from '../../ui/overlay';
import { RowMenu, useDialog } from '../records/dialogs';
import { Section } from '../settings/parts';
import styles from './Integrations.module.css';
import { useConditionsText, useRuleErrors } from './labels';
import { ruleChanges, usePqlRules, type PqlRule } from './pql';
import { RuleDialog } from './RuleDialog';

type Product = Schemas['Product'];

/**
 * A product's PQL rules (docs/SPEC.md R-3.10.8 to R-3.10.10, R-5.1.19): each with its conditions in a
 * sentence, its score and whether it is active; a rule is added or edited with the condition builder
 * and deleted after asking. Every change evaluates the product's new and qualified leads again, which
 * the toast counts.
 */
export function PqlRules({ product }: { product: Product }) {
  const { t } = useTranslation('integrations');
  const rules = usePqlRules(product.id);
  const conditionsText = useConditionsText();
  const edit = useDialog<PqlRule>();
  const remove = useDialog<PqlRule>();
  const columns: Column<PqlRule>[] = [
    { key: 'name', header: t('rules.columns.name'), cell: (r) => r.name },
    {
      key: 'conditions',
      header: t('rules.columns.conditions'),
      cell: (r) => <span className={styles['data']}>{conditionsText(r.conditions)}</span>,
    },
    { key: 'score', header: t('rules.columns.score'), numeric: true, cell: (r) => String(r.score) },
    {
      key: 'active',
      header: t('rules.columns.state'),
      cell: (r) =>
        r.active ? (
          <Badge tone="success">{t('rules.active')}</Badge>
        ) : (
          <Badge tone="neutral">{t('rules.inactive')}</Badge>
        ),
    },
  ];
  const newButton = (
    <Button
      variant="primary"
      onClick={() => {
        edit.show(null);
      }}
    >
      {t('rules.new')}
    </Button>
  );
  // An archived product takes no new rules (R-3.10.1, R-3.10.8); its own stay manageable.
  const archived = product.archivedAt !== undefined;
  const title = t('rules.title', { product: product.name });
  return (
    <Section
      id="integrations-pql-rules"
      title={title}
      description={t('rules.description')}
      action={archived ? undefined : newButton}
    >
      {archived ? <p className={styles['muted']}>{t('rules.archivedNote')}</p> : null}
      {rules.isError ? <ErrorMessage error={rules.error} /> : null}
      <Table
        caption={title}
        columns={columns}
        rows={rules.data ?? []}
        rowKey={(r) => r.id}
        loading={rules.isPending}
        empty={
          <EmptyState
            headingLevel={3}
            title={t('rules.emptyTitle')}
            description={archived ? undefined : t('rules.emptyText')}
            action={archived ? undefined : newButton}
          />
        }
        rowActions={(r) => (
          <RowMenu
            name={r.name}
            actions={[
              {
                label: t('rules.edit'),
                onSelect: () => {
                  edit.show(r);
                },
              },
              {
                label: t('rules.delete'),
                onSelect: () => {
                  remove.show(r);
                },
              },
            ]}
          />
        )}
      />
      <RuleDialog
        key={edit.session}
        open={edit.open}
        onOpenChange={edit.setOpen}
        product={product}
        rule={edit.target}
      />
      {remove.target ? (
        <DeleteRule
          key={`delete-${String(remove.session)}`}
          rule={remove.target}
          open={remove.open}
          onOpenChange={remove.setOpen}
        />
      ) : null}
    </Section>
  );
}

/** Deletes a rule after asking, for good (R-3.10.8); the leads it flagged are evaluated again. */
function DeleteRule({
  rule,
  open,
  onOpenChange,
}: {
  rule: PqlRule;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('integrations');
  const errors = useRuleErrors();
  const toast = useToast();
  const remove = useCommand('/v1/commands/pql_rule.delete', ruleChanges);
  return (
    <Confirm
      open={open}
      onOpenChange={onOpenChange}
      title={t('rules.deleteTitle', { name: rule.name })}
      description={t('rules.deleteText')}
      confirmLabel={t('rules.deleteConfirm')}
      onConfirm={() =>
        remove.mutateAsync({ body: { ruleId: rule.id } }).then(() => {
          toast.success(t('rules.deleted', { name: rule.name }));
        })
      }
    >
      {remove.isError ? <ErrorMessage error={remove.error} messages={errors} /> : null}
    </Confirm>
  );
}
