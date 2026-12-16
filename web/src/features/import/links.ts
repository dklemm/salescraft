// The import wizard's addresses (docs/SPEC.md R-5.1.20), for the pages that link to it: kept apart from
// the wizard itself, which is loaded only when it opens.
import { queryString } from '../../app/router';
import type { ImportKind } from './api';

/** The wizard's start: a new file. */
export const IMPORT_PATH = '/import';

/** The wizard's start for a file of a kind (`?kind=`), into a line when one is given (`?line=`). */
export function importStartPath(kind: ImportKind, line?: string): string {
  return `${IMPORT_PATH}${queryString({ kind, line })}`;
}
