// docs/SPEC.md R-3.2.4 to R-3.2.6 and R-5.1.8: the pipelines settings: one line at a time (in the
// address), a new pipeline from a template, and the stage editor: add, change, reorder (If-Match the
// pipeline's version), delete (a stage with deals only with a stage for them); rename and archive.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';

import type { Schemas } from '../../api/client';
import { fakeServer, json, LINE_A, LINE_B, me, problem, type FakeServer } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { SelectedLineContext } from '../shell/selectedLine';
import { Pipelines, wholeNumber } from './Pipelines';
import { SettingsPage } from './Settings';

/** The element at `index`, failing the test when there is none. */
function nth<T>(items: T[], index: number): T {
  const item = items[index];
  if (item === undefined) throw new Error(`no element at ${String(index)}`);
  return item;
}

const P = '01900000-0000-7000-8000-0000000000a1';

function stage(n: number, name: string, winProbability: number, rottingDays: number): Schemas['Stage'] {
  return {
    id: `01900000-0000-7000-8000-00000000050${String(n)}`,
    pipelineId: P,
    name,
    position: n,
    winProbability,
    rottingDays,
    version: 2,
  };
}

const STAGES = [
  stage(1, 'Lead in', 10, 14),
  stage(2, 'Proposal sent', 50, 21),
  stage(3, 'Contract sent', 90, 0),
];

const PIPELINE: Schemas['Pipeline'] = {
  id: P,
  businessLineId: LINE_A.id,
  name: 'Consulting',
  motionType: 'consulting',
  position: 1,
  stages: STAGES,
  version: 7,
  createdAt: '2026-12-01T10:00:00Z',
};

function server(): FakeServer {
  return fakeServer({
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/pipelines': (s) =>
      json(200, { pipelines: s.query.get('businessLine') === LINE_A.id ? [PIPELINE] : [] }),
    'POST /v1/commands/pipeline.create': json(200, PIPELINE),
    'POST /v1/commands/pipeline.update': json(200, { pipeline: PIPELINE, changes: [] }),
    'POST /v1/commands/pipeline.archive': json(200, { pipeline: PIPELINE, changes: [] }),
    'POST /v1/commands/stage.create': json(200, { pipeline: PIPELINE, stage: STAGES[0] }),
    'POST /v1/commands/stage.update': json(200, { stage: STAGES[0], changes: [] }),
    'POST /v1/commands/stage.reorder': json(200, PIPELINE),
    'POST /v1/commands/stage.delete': json(200, PIPELINE),
  });
}

function show(s = server(), { path = '/settings/pipelines', line = 'all' } = {}) {
  renderWith(
    <SelectedLineContext value={{ line, select: () => undefined }}>
      <ToastProvider>
        <SettingsPage me={me('admin')}>
          <Pipelines />
        </SettingsPage>
      </ToastProvider>
    </SelectedLineContext>,
    s.api,
    { path },
  );
  return { s, user: userEvent.setup() };
}

async function stageRows() {
  const table = await screen.findByRole('table', { name: 'Stages of Consulting' });
  return within(table).getAllByRole('row').slice(1);
}

async function rowAction(user: UserEvent, name: string, action: string) {
  await user.click(await screen.findByRole('button', { name: `Actions for ${name}` }));
  await user.click(await screen.findByRole('menuitem', { name: action }));
}

const dialogNamed = (name: string) => screen.findByRole('dialog', { name });

describe('Pipelines', () => {
  it('shows the pipelines of the first line, each with its motion and its stages', async () => {
    const { s } = show();
    const region = await screen.findByRole('region', { name: 'Consulting' });
    expect(within(region).getByText('Consulting', { selector: 'span' })).toBeInTheDocument();
    const cells = (await stageRows()).map((r) =>
      within(r)
        .getAllByRole('cell')
        .slice(0, 3)
        .map((c) => c.textContent.replace(/^(Stage|Win probability|Rotting after)/, '')),
    );
    expect(cells).toEqual([
      ['Lead in', '10%', '14 days'],
      ['Proposal sent', '50%', '21 days'],
      ['Contract sent', '90%', 'Never'],
    ]);
    expect(s.to('GET /v1/pipelines')[0]?.query.get('businessLine')).toBe(LINE_A.id);
  });

  it('follows the line in the address, else the switcher’s, and keeps a choice in the address', async () => {
    const { user } = show(server(), { line: LINE_B.id });
    expect(await screen.findByRole('heading', { name: 'Product X has no pipeline yet' })).toBeInTheDocument();
    await user.click(screen.getByRole('combobox', { name: 'Business line' }));
    await user.click(await screen.findByRole('option', { name: 'Consulting' }));
    expect(await screen.findByRole('region', { name: 'Consulting' })).toBeInTheDocument();
    expect(window.location.search).toBe(`?line=${LINE_A.id}`);
  });

  it('creates a pipeline from a template, or an empty one with its motion type', async () => {
    const { s, user } = show(server(), { path: `/settings/pipelines?line=${LINE_A.id}` });
    await stageRows();
    await user.click(nth(screen.getAllByRole('button', { name: 'New pipeline' }), 0));
    let dialog = await dialogNamed('New pipeline for Consulting');
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Retainers');
    await user.click(within(dialog).getByRole('radio', { name: 'SaaS sales' }));
    await user.click(within(dialog).getByRole('button', { name: 'Create pipeline' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(s.to('POST /v1/commands/pipeline.create')[0]?.body).toEqual({
      businessLineId: LINE_A.id,
      name: 'Retainers',
      template: 'saas_sales',
    });

    await user.click(nth(screen.getAllByRole('button', { name: 'New pipeline' }), 0));
    dialog = await dialogNamed('New pipeline for Consulting');
    await user.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'Own');
    await user.click(within(dialog).getByRole('radio', { name: "No stages: I'll add my own" }));
    await user.click(within(dialog).getByRole('combobox', { name: 'How deals are valued' }));
    await user.click(await screen.findByRole('option', { name: 'General' }));
    await user.click(within(dialog).getByRole('button', { name: 'Create pipeline' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/pipeline.create')).toHaveLength(2);
    });
    expect(s.to('POST /v1/commands/pipeline.create')[1]?.body).toEqual({
      businessLineId: LINE_A.id,
      name: 'Own',
      template: 'empty',
      motionType: 'generic',
    });
  });

  it('adds a stage at the end with the pipeline’s version, after checking the numbers', async () => {
    const { s, user } = show();
    await stageRows();
    await user.click(screen.getByRole('button', { name: 'Add stage' }));
    const dialog = await dialogNamed('New stage in Consulting');
    await user.type(within(dialog).getByRole('textbox', { name: 'Stage' }), 'Won back');
    await user.type(within(dialog).getByRole('textbox', { name: 'Win probability' }), '120');
    await user.click(within(dialog).getByRole('button', { name: 'Add stage' }));
    expect(within(dialog).getByText('Enter a whole number from 0 to 100.')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/stage.create')).toEqual([]);
    // The bounds the hints and errors name are the ones the dialog checks (R-3.2.6).
    expect(within(dialog).getByRole('textbox', { name: 'Win probability' })).toHaveAccessibleDescription(
      /\(0–100\)/,
    );
    await user.type(within(dialog).getByRole('textbox', { name: 'Rotting after' }), '366');
    await user.click(within(dialog).getByRole('button', { name: 'Add stage' }));
    expect(
      within(dialog).getByText('Enter a whole number of days from 1 to 365, or leave it empty.'),
    ).toBeInTheDocument();
    expect(within(dialog).getByRole('textbox', { name: 'Rotting after' })).toHaveAccessibleDescription(
      /\(1–365\)/,
    );
    await user.clear(within(dialog).getByRole('textbox', { name: 'Rotting after' }));
    await user.clear(within(dialog).getByRole('textbox', { name: 'Win probability' }));
    await user.type(within(dialog).getByRole('textbox', { name: 'Win probability' }), '35');
    await user.type(within(dialog).getByRole('textbox', { name: 'Rotting after' }), '10');
    await user.click(within(dialog).getByRole('button', { name: 'Add stage' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/stage.create')).toHaveLength(1);
    });
    const [sent] = s.to('POST /v1/commands/stage.create');
    expect(sent?.body).toEqual({ pipelineId: P, name: 'Won back', winProbability: 35, rottingDays: 10 });
    expect(sent?.headers.get('If-Match')).toBe('"7"');
  });

  it('changes a stage with its own version, sending only what changed; empty rotting is never', async () => {
    const { s, user } = show();
    await stageRows();
    await rowAction(user, 'Lead in', 'Edit');
    const dialog = await dialogNamed('Edit Lead in');
    expect(within(dialog).getByRole('textbox', { name: 'Win probability' })).toHaveValue('10');
    await user.clear(within(dialog).getByRole('textbox', { name: 'Rotting after' }));
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/stage.update')).toHaveLength(1);
    });
    const [sent] = s.to('POST /v1/commands/stage.update');
    expect(sent?.body).toEqual({ stageId: STAGES[0]?.id, rottingDays: 0 });
    expect(sent?.headers.get('If-Match')).toBe('"2"');
  });

  it('moves a stage down or up with the whole new order', async () => {
    const { s, user } = show();
    await stageRows();
    await user.click(await screen.findByRole('button', { name: 'Actions for Lead in' }));
    expect(await screen.findByRole('menuitem', { name: 'Move up' })).toHaveAttribute('aria-disabled', 'true');
    await user.click(screen.getByRole('menuitem', { name: 'Move down' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/stage.reorder')).toHaveLength(1);
    });
    const [sent] = s.to('POST /v1/commands/stage.reorder');
    expect(sent?.body).toEqual({ pipelineId: P, stageIds: [STAGES[1]?.id, STAGES[0]?.id, STAGES[2]?.id] });
    expect(sent?.headers.get('If-Match')).toBe('"7"');
  });

  it('says a refused reorder above the stages', async () => {
    const s = server();
    s.on('POST /v1/commands/stage.reorder', problem(409, 'version_conflict'));
    const { user } = show(s);
    await stageRows();
    await rowAction(user, 'Contract sent', 'Move up');
    expect(await screen.findByRole('alert')).toHaveTextContent('Someone else changed this');
  });

  it('deletes a stage after asking; one with deals once a stage for them is chosen', async () => {
    const s = server();
    let calls = 0;
    s.on('POST /v1/commands/stage.delete', () => {
      calls += 1;
      return calls === 1 ? problem(409, 'stage_has_deals') : json(200, PIPELINE);
    });
    const { user } = show(s);
    await stageRows();
    await rowAction(user, 'Proposal sent', 'Delete');
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete the stage Proposal sent?' });
    await user.click(within(confirm).getByRole('button', { name: 'Delete stage' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent('This stage still has deals.');
    await user.click(within(confirm).getByRole('combobox', { name: 'Move its deals to' }));
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual([
      'Lead in',
      'Contract sent',
    ]);
    await user.click(screen.getByRole('option', { name: 'Contract sent' }));
    await user.click(within(confirm).getByRole('button', { name: 'Delete stage' }));
    await waitFor(() => {
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    });
    const sent = s.to('POST /v1/commands/stage.delete');
    expect(sent.map((x) => x.body)).toEqual([
      { stageId: STAGES[1]?.id },
      { stageId: STAGES[1]?.id, moveDealsTo: STAGES[2]?.id },
    ]);
    expect(sent[1]?.headers.get('If-Match')).toBe('"2"');
  });

  it('renames and archives a pipeline with its version', async () => {
    const { s, user } = show();
    await stageRows();
    await rowAction(user, 'Consulting', 'Rename');
    const dialog = await dialogNamed('Rename Consulting');
    const name = within(dialog).getByRole('textbox', { name: 'Name' });
    await user.clear(name);
    await user.type(name, 'Consulting EU');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/pipeline.update')).toHaveLength(1);
    });
    expect(s.to('POST /v1/commands/pipeline.update')[0]?.body).toEqual({
      pipelineId: P,
      name: 'Consulting EU',
    });

    await rowAction(user, 'Consulting', 'Archive');
    const confirm = await screen.findByRole('alertdialog', { name: 'Archive Consulting?' });
    await user.click(within(confirm).getByRole('button', { name: 'Archive' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/pipeline.archive')).toHaveLength(1);
    });
    expect(s.to('POST /v1/commands/pipeline.archive')[0]?.headers.get('If-Match')).toBe('"7"');
  });

  it('sends no rename when the name is unchanged', async () => {
    const { s, user } = show();
    await stageRows();
    await rowAction(user, 'Consulting', 'Rename');
    const dialog = await dialogNamed('Rename Consulting');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(s.to('POST /v1/commands/pipeline.update')).toEqual([]);
  });

  it('asks for a business line first when there is none', async () => {
    const s = server();
    s.on('GET /v1/business-lines', json(200, { businessLines: [] }));
    show(s);
    expect(await screen.findByRole('heading', { name: 'Create a business line first' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'New business line' })).toHaveAttribute(
      'href',
      '/settings/lines',
    );
  });

  it('reads whole numbers in a range', () => {
    expect(wholeNumber(' 42 ', 0, 100)).toBe(42);
    expect(wholeNumber('101', 0, 100)).toBeNull();
    expect(wholeNumber('4.5', 0, 100)).toBeNull();
    expect(wholeNumber('', 0, 100)).toBeNull();
    expect(wholeNumber('0', 1, 365)).toBeNull();
  });
});
