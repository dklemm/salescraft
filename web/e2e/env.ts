// What scripts/e2e.sh hands the runner (docs/proposals/design-system.md §3.9), read once. A missing
// value stops the run at its start, naming it, rather than failing every test somewhere later.

function required(name: string): string {
  const value = process.env[name];
  if (value === undefined || value === '') {
    throw new Error(`${name} is not set: run the suite with scripts/e2e.sh (make e2e)`);
  }
  return value;
}

/** The suite's settings: where crmd and Mailpit are, and the workspace owner's first-password link. */
export const env = {
  /** crmd as the browsers reach it (CRM_PUBLIC_URL of the stack: deploy/compose.e2e.yml). */
  baseURL: required('E2E_BASE_URL'),
  /** Mailpit's HTTP API on the stack's network. */
  mailpitURL: required('E2E_MAILPIT_URL'),
  ownerEmail: required('E2E_OWNER_EMAIL'),
  /** The set-password link `crmd admin create-workspace` printed; the owner's setup uses it once. */
  ownerLink: required('E2E_OWNER_LINK'),
  /** The password the setup gives the owner. */
  ownerPassword: required('E2E_OWNER_PASSWORD'),
  /** Narrows the run to the tests whose title matches (make e2e E2E_GREP=…); empty runs all. */
  grep: process.env['E2E_GREP'] ?? '',
  ci: (process.env['CI'] ?? '') !== '',
};
