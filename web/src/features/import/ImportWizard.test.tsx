// docs/SPEC.md R-5.1.20 (docs/proposals/inbound.md §3 "Web", §5 "import wizard steps and error display"):
// the import wizard. 1 the file, what it holds and its line, uploaded as base64 (import.upload); 2 the
// columns with sample values and the server's suggested targets, at /import/<id>, so a reload resumes
// there; 3 the dry run with the choices (duplicates, contact basis preselected cold, relationship
// status), its counts as tiles and its rows in error; 4 the run (import.run) and its result. Refusals are
// said where they happen; file cells and names show as text.
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';

import type { Schemas } from '../../api/client';
import { matchPath, useRouter } from '../../app/router';
import { fakeServer, json, LINE_A, LINE_B, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import type { ImportDetail } from './api';
import { ImportWizard } from './ImportWizard';

const IMP = '01900000-0000-7000-8000-0000000000c1';

const INDUSTRY: Schemas['CustomField'] = {
  id: 'cf-industry',
  key: 'industry',
  label: 'Industry',
  entityType: 'organisation',
  type: 'text',
  required: false,
  options: [],
  position: 1,
  version: 1,
  createdAt: '2026-12-01T10:00:00Z',
};
const BUDGET: Schemas['CustomField'] = {
  ...INDUSTRY,
  id: 'cf-budget',
  key: 'budget',
  label: 'Budget',
  type: 'money',
};
const SEGMENT: Schemas['CustomField'] = {
  ...INDUSTRY,
  id: 'cf-segment',
  key: 'segment',
  label: 'Segment',
  entityType: 'lead',
  businessLineId: LINE_A.id,
  required: true,
};

const DETAIL: ImportDetail = {
  id: IMP,
  kind: 'leads',
  businessLineId: LINE_A.id,
  fileName: 'Messe 2026.csv',
  contentSha256: 'ab'.repeat(32),
  createdAt: '2026-12-15T10:00:00Z',
  createdBy: { kind: 'user', id: 'user-olive' },
  delimiter: ';',
  encoding: 'utf-8',
  expiresAt: '2026-12-22T10:00:00Z',
  header: ['E-Mail', 'Firma', 'Notizen', 'Branche'],
  rowCount: 3,
  sample: [
    ['ada@example.com', 'Acme AG', '=HYPERLINK("http://evil")', 'Software'],
    ['not-an-email', 'Globex', '', ''],
    ['grace@example.com', 'Initech', '<b>vip</b>', 'Retail'],
  ],
  sizeBytes: 180,
  status: 'uploaded',
  suggestedMapping: ['person.email', 'organisation.name', '', 'organisation.custom.industry'],
  updatedAt: '2026-12-15T10:00:00Z',
  version: 1,
};

const COUNTS: Schemas['ImportCounts'] = {
  rows: 3,
  create: 2,
  update: 0,
  unchanged: 0,
  skip: 0,
  error: 1,
  people: { created: 2, updated: 0 },
  organisations: { created: 2, updated: 1 },
  leads: { created: 2, updated: 0 },
  relationships: { created: 4, updated: 0 },
};

const PREVIEW: Schemas['ImportPreview'] = {
  counts: COUNTS,
  rows: [
    { row: 2, action: 'create' },
    { row: 3, action: 'error', errors: [{ column: 0, code: 'invalid_email' }] },
    { row: 4, action: 'create', errors: [] },
  ],
};

const DONE: Schemas['Import'] = {
  ...DETAIL,
  status: 'done',
  result: {
    contactBasis: 'inbound',
    duplicates: 'fill_empty',
    counts: COUNTS,
    errors: [{ row: 3, column: 0, code: 'invalid_email' }],
    errorsOmitted: 0,
  },
};

function server(detail: ImportDetail = DETAIL): FakeServer {
  let ran = false;
  const s = fakeServer({
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/custom-fields': json(200, { customFields: [INDUSTRY, BUDGET, SEGMENT] }),
    'POST /v1/commands/import.upload': json(200, { ...DETAIL, sample: undefined }),
    [`GET /v1/imports/${IMP}`]: () => json(200, ran ? { ...DONE, sample: [], suggestedMapping: [] } : detail),
    [`GET /v1/imports/${IMP}/preview`]: json(200, PREVIEW),
    'POST /v1/commands/import.run': () => {
      ran = true;
      return json(200, DONE);
    },
    'POST /v1/commands/import.discard': json(200, { ...DETAIL, status: 'discarded' }),
  });
  return s;
}

/** The wizard as the app routes it: `/import`, or `/import/<id>`. */
function Routed() {
  const { path } = useRouter();
  const id = matchPath('/import/:id', path)?.['id'];
  return <ImportWizard key={path} importId={id} />;
}

function show(s = server(), path = '/import') {
  renderWith(<Routed />, s.api, { path });
  return { s, user: userEvent.setup() };
}

async function choose(user: UserEvent, field: string, option: string, scope: HTMLElement = document.body) {
  await user.click(within(scope).getByRole('combobox', { name: field }));
  await user.click(await screen.findByRole('option', { name: option }));
}

/** Chooses the file through "Choose a file" (the browser's chooser, which the test answers). */
async function chooseFile(user: UserEvent, file: File) {
  await user.click(screen.getByRole('button', { name: /^Choose (a|another) file$/ }));
  const input = document.querySelector<HTMLInputElement>('input[data-file-picker]');
  if (input === null) throw new Error('no file chooser opened');
  await user.upload(input, file);
}

const csv = (text: string, name = 'Messe 2026.csv') => new File([text], name, { type: 'text/csv' });

async function mappingTable() {
  return screen.findByRole('table', { name: 'Columns of the file' });
}

describe('ImportWizard', () => {
  it('uploads the file with what it holds and its line, then maps its columns', async () => {
    const { s, user } = show();
    expect(screen.getByRole('list', { name: 'Import steps' })).toHaveTextContent(
      '1File2Columns3Dry run4Result',
    );
    await user.click(screen.getByRole('radio', { name: 'Leads' }));
    await choose(user, 'Business line', 'Consulting');
    const text = 'E-Mail;Firma\nada@example.com;Acme AG\n';
    await chooseFile(user, csv(text));
    expect(screen.getByText(/^Messe 2026\.csv \(/)).toBeInTheDocument();
    // The chooser's input is gone once it answered.
    expect(document.querySelector('input[data-file-picker]')).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Upload and map columns' }));

    await mappingTable();
    expect(window.location.pathname).toBe(`/import/${IMP}`);
    expect(s.to('POST /v1/commands/import.upload').map((x) => x.body)).toEqual([
      {
        kind: 'leads',
        businessLineId: LINE_A.id,
        fileName: 'Messe 2026.csv',
        content: Buffer.from(text).toString('base64'),
      },
    ]);
  });

  it('takes a dropped file too, and a people file without a line', async () => {
    const { s, user } = show();
    const zone = screen.getByRole('group', { name: 'Drop a CSV file here' });
    const file = csv('email\nada@example.com\n', 'people.csv');
    fireEvent.drop(zone, { dataTransfer: { files: [file] } });
    expect(await screen.findByText(/^people\.csv \(/)).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'Business line' })).toHaveTextContent('No business line');
    await user.click(screen.getByRole('button', { name: 'Upload and map columns' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/import.upload')).toHaveLength(1);
    });
    expect(s.to('POST /v1/commands/import.upload')[0]?.body).toMatchObject({
      kind: 'people',
      fileName: 'people.csv',
    });
    expect(s.to('POST /v1/commands/import.upload')[0]?.body).not.toHaveProperty('businessLineId');
  });

  it('starts from the kind and line the address names (the leads inbox’s link)', async () => {
    show(server(), `/import?kind=leads&line=${LINE_B.id}`);
    expect(screen.getByRole('radio', { name: 'Leads' })).toBeChecked();
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Business line' })).toHaveTextContent('Product X');
    });
  });

  it('asks for the file and a leads file’s line, and refuses a file over 5 MB, without sending', async () => {
    const { s, user } = show();
    await user.click(screen.getByRole('radio', { name: 'Leads' }));
    await user.click(screen.getByRole('button', { name: 'Upload and map columns' }));
    expect(screen.getByRole('alert')).toHaveTextContent('Choose the file to import.');
    await chooseFile(user, csv('a\n1\n'));
    await user.click(screen.getByRole('button', { name: 'Upload and map columns' }));
    expect(screen.getByRole('combobox', { name: 'Business line' })).toHaveAccessibleDescription(
      /Choose the line the leads go to\./,
    );
    await chooseFile(user, new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'huge.csv'));
    expect(screen.getByRole('alert')).toHaveTextContent('This file is larger than 5 MB.');
    await choose(user, 'Business line', 'Consulting');
    await user.click(screen.getByRole('button', { name: 'Upload and map columns' }));
    expect(s.to('POST /v1/commands/import.upload')).toEqual([]);
  });

  it('says a file the server cannot read, and stays on the file', async () => {
    const s = server();
    s.on(
      'POST /v1/commands/import.upload',
      problem(422, 'import_file_invalid', { detail: 'line 3: a quote out of place' }),
    );
    const { user } = show(s);
    await chooseFile(user, csv('a"b\n'));
    await user.click(screen.getByRole('button', { name: 'Upload and map columns' }));
    expect(await screen.findByRole('alert')).toHaveTextContent("This file can't be read as a CSV file");
    expect(window.location.pathname).toBe('/import');
  });

  it('resumes at the columns on reload: samples as text, suggested targets, required fields marked', async () => {
    const { s } = show(server(), `/import/${IMP}`);
    const table = await mappingTable();
    expect(
      screen.getByRole('list', { name: 'Import steps' }).querySelector('[aria-current="step"]'),
    ).toHaveTextContent('Columns');
    expect(screen.getByText('Messe 2026.csv')).toBeInTheDocument();
    expect(screen.getByText('3 rows')).toBeInTheDocument();
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows.map((r) => within(r).getByRole('combobox').textContent)).toEqual([
      'Person: Email',
      'Organization: Name',
      "Don't import",
      'Organization: Industry',
    ]);
    // Three sample values, as the file has them: text, never a formula or markup.
    expect(
      within(present(rows[0]))
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual(['ada@example.com', 'not-an-email', 'grace@example.com']);
    expect(within(present(rows[2])).getByText('=HYPERLINK("http://evil")')).toBeInTheDocument();
    expect(table.querySelector('b')).toBeNull();
    // The line's own required lead field is marked; a money field is not offered (#a112).
    await userEvent
      .setup()
      .click(within(present(rows[2])).getByRole('combobox', { name: 'Import Notizen as' }));
    expect(await screen.findByRole('option', { name: 'Lead: Segment (required)' })).toBeInTheDocument();
    expect(screen.queryByRole('option', { name: /Budget/ })).toBeNull();
    // A target is used once: the column that has it keeps it.
    expect(screen.getByRole('option', { name: 'Person: Email' })).toHaveAttribute('aria-disabled', 'true');
    expect(s.to('GET /v1/custom-fields')[0]?.query.get('businessLine')).toBe(LINE_A.id);
  });

  it('previews with the choices, shows the counts and rows in error, then runs and shows the result', async () => {
    const { s, user } = show(server(), `/import/${IMP}`);
    const table = await mappingTable();
    const notes = within(table).getByRole('combobox', { name: 'Import Notizen as' });
    await user.click(notes);
    await user.click(await screen.findByRole('option', { name: 'Lead: Title' }));
    await user.click(screen.getByRole('button', { name: 'Preview the import' }));

    const dryRun = await screen.findByRole('region', { name: 'What the import will do' });
    await within(dryRun).findByText('New');
    const mapping = ['person.email', 'organisation.name', 'lead.title', 'organisation.custom.industry'];
    const first = s.to(`GET /v1/imports/${IMP}/preview`)[0]?.query;
    expect(first?.get('mapping')).toBe(JSON.stringify(mapping));
    expect(first?.get('duplicates')).toBe('fill_empty');
    expect(first?.get('contactBasis')).toBe('cold');
    expect(first?.get('relationshipStatus')).toBe('prospect');
    expect(screen.getByRole('radio', { name: 'Cold' })).toBeChecked();
    expect(
      screen.getByText(/Choose anything warmer than Cold only if it holds for every row\./),
    ).toBeInTheDocument();
    const tiles = within(dryRun)
      .getAllByText(/^(New|Updated|Unchanged|Skipped|With errors)$/)
      .map((label) => label.parentElement?.textContent);
    expect(tiles).toEqual(['New 2 ', 'Updated 0 ', 'Unchanged 0 ', 'Skipped 0 ', 'With errors 1 ']);
    const errors = within(dryRun).getByRole('table', { name: "Rows that can't be imported" });
    expect(
      within(errors)
        .getAllByRole('row')
        .slice(1)
        .map((r) =>
          within(r)
            .getAllByRole('cell')
            .map((c) => c.textContent),
        ),
    ).toEqual([['3', 'ColumnE-Mail', 'ProblemNot an email address']]);

    await user.click(screen.getByRole('radio', { name: 'Inbound' }));
    await waitFor(() => {
      expect(s.to(`GET /v1/imports/${IMP}/preview`).at(-1)?.query.get('contactBasis')).toBe('inbound');
    });

    await user.click(screen.getByRole('button', { name: 'Import 3 rows' }));
    expect(await screen.findByRole('heading', { name: 'Messe 2026.csv is imported' })).toBeInTheDocument();
    expect(s.to('POST /v1/commands/import.run').map((x) => x.body)).toEqual([
      {
        importId: IMP,
        mapping,
        duplicates: 'fill_empty',
        contactBasis: 'inbound',
        relationshipStatus: 'prospect',
      },
    ]);
    expect(screen.getByText('Leads added').parentElement).toHaveTextContent('Leads added 2');
    expect(screen.getByText('No person and 1 organization updated.')).toBeInTheDocument();
    expect(screen.getByRole('table', { name: "Rows that can't be imported" })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open the imported leads' })).toHaveAttribute(
      'href',
      `/leads?line=${LINE_A.id}&status=all&source=import`,
    );
    expect(screen.getByRole('link', { name: 'Import another file' })).toHaveAttribute('href', '/import');
  });

  it('goes back to the columns with the mapping kept, and says a mapping the server refuses', async () => {
    const s = server();
    const { user } = show(s, `/import/${IMP}`);
    const table = await mappingTable();
    await user.click(within(table).getByRole('combobox', { name: 'Import E-Mail as' }));
    await user.click(await screen.findByRole('option', { name: "Don't import" }));
    s.on(`GET /v1/imports/${IMP}/preview`, problem(422, 'import_mapping_invalid'));
    await user.click(screen.getByRole('button', { name: 'Preview the import' }));
    expect(await screen.findByRole('alert')).toHaveTextContent("This mapping can't be imported.");
    expect(screen.getByRole('button', { name: 'Import 3 rows' })).toBeDisabled();
    await user.click(screen.getByRole('button', { name: 'Back to columns' }));
    expect(await screen.findByRole('combobox', { name: 'Import E-Mail as' })).toHaveTextContent(
      "Don't import",
    );
  });

  /** Opens the dry run of the upload, with its first counts shown. */
  async function dryRun(user: UserEvent) {
    await mappingTable();
    await user.click(screen.getByRole('button', { name: 'Preview the import' }));
    const region = await screen.findByRole('region', { name: 'What the import will do' });
    await within(region).findByText('New');
    return region;
  }

  // R-3.9.9, R-5.1.20: what the person sees is what the run does.
  it('waits for the dry run of a changed choice before it runs', async () => {
    const s = server();
    const { user } = show(s, `/import/${IMP}`);
    await dryRun(user);
    const runButton = screen.getByRole('button', { name: 'Import 3 rows' });
    await waitFor(() => {
      expect(runButton).toBeEnabled();
    });
    let answer: (r: Response) => void = () => undefined;
    s.on(
      `GET /v1/imports/${IMP}/preview`,
      () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    );
    await user.click(screen.getByRole('radio', { name: "Replace its fields with the row's" }));
    await waitFor(() => {
      expect(s.to(`GET /v1/imports/${IMP}/preview`).at(-1)?.query.get('duplicates')).toBe('overwrite');
    });
    expect(runButton).toBeDisabled();
    expect(screen.getByRole('region', { name: 'What the import will do' })).toHaveAttribute(
      'aria-busy',
      'true',
    );
    answer(json(200, PREVIEW));
    await waitFor(() => {
      expect(runButton).toBeEnabled();
    });
  });

  it('does not read the finished import’s dry run again after the run', async () => {
    const s = server();
    const { user } = show(s, `/import/${IMP}`);
    await dryRun(user);
    const before = s.to(`GET /v1/imports/${IMP}/preview`).length;
    s.on(`GET /v1/imports/${IMP}/preview`, problem(409, 'import_done'));
    await user.click(screen.getByRole('button', { name: 'Import 3 rows' }));
    expect(await screen.findByRole('heading', { name: 'Messe 2026.csv is imported' })).toBeInTheDocument();
    expect(s.to(`GET /v1/imports/${IMP}/preview`)).toHaveLength(before);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it.each([
    [409, 'import_expired', 'This upload has expired. Upload the file again.'],
    [409, 'import_discarded', 'This import was discarded.'],
    [409, 'import_done', 'This import has already run.'],
  ] as const)('says a run refused with %s %s in the dry run', async (status, code, message) => {
    const s = server();
    const { user } = show(s, `/import/${IMP}`);
    await dryRun(user);
    s.on('POST /v1/commands/import.run', problem(status, code));
    await user.click(screen.getByRole('button', { name: 'Import 3 rows' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(message);
    expect(screen.getByRole('region', { name: 'What the import will do' })).toBeInTheDocument();
    expect(s.to('POST /v1/commands/import.run')).toHaveLength(1);
  });

  it('says a discard the server refuses inside the confirmation, and stays', async () => {
    const s = server();
    s.on('POST /v1/commands/import.discard', problem(409, 'import_done'));
    const { user } = show(s, `/import/${IMP}`);
    await mappingTable();
    await user.click(screen.getByRole('button', { name: 'Discard' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Discard this import?' });
    await user.click(within(confirm).getByRole('button', { name: 'Discard import' }));
    expect(await within(confirm).findByText('This import has already run.')).toBeInTheDocument();
    expect(window.location.pathname).toBe(`/import/${IMP}`);
    expect(s.to('POST /v1/commands/import.discard')).toHaveLength(1);
  });

  it('says business lines that cannot be read, rather than loading for good', async () => {
    const s = server();
    s.on('GET /v1/business-lines', problem(500, 'internal'));
    show(s, `/import/${IMP}`);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Import another file' })).toHaveAttribute('href', '/import');
    expect(screen.queryByText('Loading…')).toBeNull();
  });

  it('discards an upload after asking, and starts again', async () => {
    const { s, user } = show(server(), `/import/${IMP}`);
    await mappingTable();
    await user.click(screen.getByRole('button', { name: 'Discard' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Discard this import?' });
    await user.click(within(confirm).getByRole('button', { name: 'Discard import' }));
    await waitFor(() => {
      expect(window.location.pathname).toBe('/import');
    });
    expect(s.to('POST /v1/commands/import.discard').map((x) => x.body)).toEqual([{ importId: IMP }]);
    expect(await screen.findByRole('button', { name: 'Upload and map columns' })).toBeInTheDocument();
  });

  it.each([
    ['discarded', 'This import was discarded'],
    ['expired', 'This upload has expired'],
  ] as const)('says an upload that is %s is gone', async (status, heading) => {
    show(server({ ...DETAIL, status, sample: [] }), `/import/${IMP}`);
    expect(await screen.findByRole('heading', { name: heading })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Import another file' })).toHaveAttribute('href', '/import');
  });

  it('says an import that is not there, or out of sight', async () => {
    const s = server();
    s.on(`GET /v1/imports/${IMP}`, problem(404, 'import_not_found'));
    show(s, `/import/${IMP}`);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "This import no longer exists, or you can't see it.",
    );
  });
});

function present<T>(value: T | undefined): T {
  if (value === undefined) throw new Error('missing');
  return value;
}
