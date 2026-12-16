// The import's names for kinds, targets, choices and row errors in the reader's language, and the
// refusals of the import commands (docs/SPEC.md R-3.9.8 to R-3.9.10) as messages.
import { useTranslation } from 'react-i18next';

import type { Messages } from '../../ui/messages';
import { entityOf, type RowErrorCode, type TargetOption } from './api';

export function useImportErrors(): Messages {
  const { t } = useTranslation('import');
  return {
    invalid_input: t('common:errors.invalidInput'),
    import_file_invalid: t('errors.fileInvalid'),
    body_too_large: t('errors.fileTooLarge'),
    import_mapping_invalid: t('errors.mappingInvalid'),
    import_not_found: t('errors.gone'),
    import_done: t('errors.done'),
    import_discarded: t('errors.discarded'),
    import_expired: t('errors.expired'),
    business_line_not_found: t('errors.lineGone'),
    business_line_archived: t('errors.lineArchived'),
  };
}

/** A column's target for a person: "Person · Email", or a custom field's label with its record. */
export function useTargetLabel(): (option: TargetOption | string) => string {
  const { t } = useTranslation('import');
  return (option) => {
    const target = typeof option === 'string' ? option : option.target;
    const entity = entityOf(target);
    if (entity === undefined) return target;
    const record = t(`entity.${entity}`);
    if (typeof option !== 'string' && 'field' in option) {
      return option.field.required
        ? t('target.customRequired', { record, label: option.field.label })
        : t('target.custom', { record, label: option.field.label });
    }
    const [, field = ''] = target.split('.');
    return t('target.field', { record, field: t(`field.${entity}.${field}`, { defaultValue: field }) });
  };
}

/** What a row error means, for a person. */
export function useRowErrorText(): (code: RowErrorCode) => string {
  const { t } = useTranslation('import');
  return (code) => t(`rowError.${code}`);
}
