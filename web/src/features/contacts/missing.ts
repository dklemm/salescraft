// The required custom fields a person or an organisation holds no value for (docs/SPEC.md R-5.1.10):
// ingest and capture.submit create records without them (R-3.10, inbound#a146), so the page and the
// lists show them as missing for members to fill in.
import type { CustomField } from '../records/CustomFieldInput';
import { isEmptyValue } from '../records/CustomFieldValue';

/** The fields, in their order, that are required and in use but have no value in `values`. */
export function missingRequired(
  fields: readonly CustomField[],
  values: Readonly<Record<string, unknown>>,
): CustomField[] {
  return fields.filter((f) => f.required && f.archivedAt === undefined && isEmptyValue(values[f.key]));
}

/**
 * Of a record's missing fields, those the editor's values still leave empty, so it is not saved yet
 * (R-5.1.10, inbound#a152). A yes/no field is never among them: its box shows "no" and is saved so.
 */
export function stillMissing(
  missing: readonly CustomField[],
  values: Readonly<Record<string, unknown>>,
): CustomField[] {
  return missingRequired(
    missing.filter((f) => f.type !== 'boolean'),
    values,
  );
}

/**
 * The editor's values with "no" (false) for each missing yes/no field it left untouched: the box
 * shows "no", so saving records what the member saw.
 */
export function withMissingNo(
  missing: readonly CustomField[],
  values: Readonly<Record<string, unknown>>,
): Record<string, unknown> {
  const no = missingRequired(
    missing.filter((f) => f.type === 'boolean'),
    values,
  ).map((f) => [f.key, false] as const);
  return { ...values, ...Object.fromEntries(no) };
}
