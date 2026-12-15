import { useTranslation } from 'react-i18next';

import type { EntityType, FieldType, LineColour, MotionType } from '../../api/catalogue';
import type { Messages } from '../../ui/messages';
import { LINE_COLOURS as THEME_LINE_COLOURS } from '../../ui/theme/lineColours';

/**
 * The twelve line colours, in the server's order (docs/SPEC.md R-3.2.1): the design system's list,
 * typed as the API's, so the compiler refuses the two drifting apart in either direction (LineBadge
 * takes the API's colour as the theme's).
 */
export const LINE_COLOURS: readonly LineColour[] = THEME_LINE_COLOURS;

export const MOTION_TYPES: readonly MotionType[] = ['consulting', 'saas_sales', 'generic'];

/** The pipeline templates (docs/SPEC.md R-3.2.5); `empty` starts without stages. */
export const TEMPLATES = ['consulting', 'saas_sales', 'generic', 'empty'] as const;
export type Template = (typeof TEMPLATES)[number];

/** The entity types with custom fields in v0.1 (leads come with the inbound proposal). */
export const ENTITY_TYPES: readonly EntityType[] = ['person', 'organisation', 'relationship', 'deal'];

/** Entity types whose records belong to a line, so a field may be one line's (R-3.8.1). */
export const LINE_ENTITY_TYPES: readonly EntityType[] = ['relationship', 'deal', 'lead'];

export const FIELD_TYPES: readonly FieldType[] = [
  'text',
  'long_text',
  'number',
  'money',
  'date',
  'boolean',
  'single_select',
  'multi_select',
  'url',
  'person_ref',
  'org_ref',
];

export const isSelectType = (type: FieldType) => type === 'single_select' || type === 'multi_select';

/** The names of the catalogue's kinds of things, in the reader's language. */
export function useSettingsLabels() {
  const { t } = useTranslation('shell');
  return {
    colour: (colour: LineColour) => t(`settings.colours.${colour}`),
    motion: (motion: MotionType) => t(`settings.motions.${motion}`),
    template: (template: Template) => t(`settings.templates.${template}`),
    entity: (entity: EntityType) => t(`settings.entities.${entity}`),
    fieldType: (type: FieldType) => t(`settings.fieldTypes.${type}`),
  };
}

/** The refusals of the catalogue's commands (docs/SPEC.md §3.2, R-3.7.1, §3.8), for a person. */
export function useSettingsErrors(): Messages {
  const { t } = useTranslation('shell');
  return {
    invalid_input: t('common:errors.invalidInput'),
    business_line_name_taken: t('settings.errors.lineNameTaken'),
    business_line_archived: t('settings.errors.lineArchived'),
    business_line_not_found: t('settings.errors.gone'),
    unknown_currency: t('settings.errors.unknownCurrency'),
    pipeline_name_taken: t('settings.errors.pipelineNameTaken'),
    pipeline_archived: t('settings.errors.pipelineArchived'),
    pipeline_not_found: t('settings.errors.gone'),
    stage_name_taken: t('settings.errors.stageNameTaken'),
    stage_not_found: t('settings.errors.gone'),
    stage_has_deals: t('settings.errors.stageHasDeals'),
    product_name_taken: t('settings.errors.productNameTaken'),
    product_archived: t('settings.errors.archived'),
    product_not_found: t('settings.errors.gone'),
    lost_reason_label_taken: t('settings.errors.labelTaken'),
    lost_reason_archived: t('settings.errors.archived'),
    lost_reason_not_found: t('settings.errors.gone'),
    activity_type_label_taken: t('settings.errors.labelTaken'),
    activity_type_key_taken: t('settings.errors.keyTaken'),
    activity_type_archived: t('settings.errors.archived'),
    activity_type_not_found: t('settings.errors.gone'),
    custom_field_label_taken: t('settings.errors.labelTaken'),
    custom_field_key_taken: t('settings.errors.keyTaken'),
    custom_field_archived: t('settings.errors.archived'),
    custom_field_not_found: t('settings.errors.gone'),
  };
}
