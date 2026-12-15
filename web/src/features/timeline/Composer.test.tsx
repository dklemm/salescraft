// docs/SPEC.md R-3.7.2, R-3.7.5 and R-5.1.11: the composer: a Markdown note or an activity (planned, or
// logged as done), each one command linked to the record; a day, or a day and a time sent as an instant.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import fc from 'fast-check';

import { json, me, problem } from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { ANNA_ID, contactServer } from '../contacts/fixtures';
import { localDay } from '../../i18n/format';
import { activityFields, dueProblem, isClockTime, newActivity } from './activityDraft';
import { linksOf } from './api';
import { Composer } from './Composer';

function show(s = contactServer()) {
  s.on('POST /v1/commands/note.create', json(200, { id: 'n' }));
  s.on('POST /v1/commands/activity.create', json(200, { id: 'a' }));
  s.on(
    'GET /v1/activity-types',
    json(200, {
      activityTypes: [
        { key: 'call', builtIn: true },
        { key: 'meeting', builtIn: true },
        { key: 'site_visit', builtIn: false, label: 'Site visit', id: 't1', version: 1 },
      ],
    }),
  );
  const user = userEvent.setup();
  renderWith(
    <ToastProvider>
      <Composer subject={{ type: 'person', id: ANNA_ID }} me={me()} />
    </ToastProvider>,
    s.api,
  );
  return { user, s };
}

describe('Composer', () => {
  it('adds a Markdown note to the record and empties itself', async () => {
    const { user, s } = show();
    const box = screen.getByRole('textbox', { name: 'Note' });
    expect(screen.getByRole('button', { name: 'Add note' })).toBeDisabled();
    await user.type(box, '**Met** at the fair');
    await user.click(screen.getByRole('button', { name: 'Add note' }));
    expect(await screen.findByText('Note added')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/note.create')[0]?.body).toEqual({
      body: '**Met** at the fair',
      personId: ANNA_ID,
    });
    expect(box).toHaveValue('');
  });

  it('says a refused note', async () => {
    const s = contactServer();
    const { user } = show(s);
    s.on('POST /v1/commands/note.create', problem(409, 'person_deleted'));
    await user.type(screen.getByRole('textbox', { name: 'Note' }), 'x');
    await user.click(screen.getByRole('button', { name: 'Add note' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('This record is deleted. Restore it first.');
  });

  it('plans an activity on a day, assigned to whoever writes it', async () => {
    const { user, s } = show();
    await user.click(screen.getByRole('tab', { name: 'Activity' }));
    await user.click(await screen.findByRole('combobox', { name: 'Type' }));
    await user.click(await screen.findByRole('option', { name: 'Site visit' }));
    await user.type(screen.getByRole('textbox', { name: 'Subject' }), ' Visit the plant ');
    const date = screen.getByRole('textbox', { name: 'Due date' });
    expect(date).toHaveValue(localDay(new Date()));
    await user.clear(date);
    await user.type(date, '2026-12-24');
    await user.click(screen.getByRole('button', { name: 'Add activity' }));
    expect(await screen.findByText('Activity added')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/activity.create')[0]?.body).toEqual({
      type: 'site_visit',
      subject: 'Visit the plant',
      dueDate: '2026-12-24',
      assigneeId: 'user-olive',
      personId: ANNA_ID,
    });
    // It starts afresh, keeping the type.
    expect(screen.getByRole('textbox', { name: 'Subject' })).toHaveValue('');
    expect(screen.getByRole('combobox', { name: 'Type' })).toHaveTextContent('Site visit');
  });

  it('logs a done activity at a time of the day, as an instant', async () => {
    const { user, s } = show();
    await user.click(screen.getByRole('tab', { name: 'Activity' }));
    await user.type(await screen.findByRole('textbox', { name: 'Subject' }), 'Quick call');
    const date = screen.getByRole('textbox', { name: 'Due date' });
    await user.clear(date);
    await user.type(date, '2026-12-14');
    await user.type(screen.getByRole('textbox', { name: 'Time' }), '09:30');
    await user.type(screen.getByRole('textbox', { name: 'Description' }), 'Talked prices');
    await user.click(screen.getByRole('checkbox', { name: 'Already done (log it)' }));
    await user.click(screen.getByRole('button', { name: 'Log activity' }));
    expect(await screen.findByText('Activity logged')).toBeInTheDocument();
    expect(s.to('POST /v1/commands/activity.create')[0]?.body).toEqual({
      type: 'call',
      subject: 'Quick call',
      dueAt: new Date('2026-12-14T09:30:00').toISOString(),
      assigneeId: 'user-olive',
      body: 'Talked prices',
      done: true,
      personId: ANNA_ID,
    });
  });

  it('says a time that is not one, and sends nothing', async () => {
    const { user, s } = show();
    await user.click(screen.getByRole('tab', { name: 'Activity' }));
    await user.type(await screen.findByRole('textbox', { name: 'Subject' }), 'X');
    await user.type(screen.getByRole('textbox', { name: 'Time' }), '25:00');
    await user.click(screen.getByRole('button', { name: 'Add activity' }));
    const time = screen.getByRole('textbox', { name: 'Time' });
    await waitFor(() => {
      expect(time).toHaveAccessibleDescription(/Enter a time as hours and minutes/);
    });
    expect(s.to('POST /v1/commands/activity.create')).toHaveLength(0);
  });

  it('says a refused activity', async () => {
    const s = contactServer();
    const { user } = show(s);
    s.on('POST /v1/commands/activity.create', problem(409, 'activity_type_archived'));
    await user.click(screen.getByRole('tab', { name: 'Activity' }));
    await user.type(await screen.findByRole('textbox', { name: 'Subject' }), 'X');
    await user.click(screen.getByRole('button', { name: 'Add activity' }));
    const panel = screen.getByRole('tabpanel', { name: 'Activity' });
    expect(await within(panel).findByRole('alert')).toHaveTextContent(
      'This activity type is no longer in use.',
    );
  });
});

describe('activity drafts', () => {
  const pad = (n: number, w = 2) => String(n).padStart(w, '0');

  it('reads every time of day from 00:00 to 23:59, and nothing else (property)', () => {
    fc.assert(
      fc.property(fc.integer({ min: 0, max: 99 }), fc.integer({ min: 0, max: 99 }), (h, m) => {
        expect(isClockTime(`${pad(h)}:${pad(m)}`)).toBe(h < 24 && m < 60);
      }),
    );
    fc.assert(
      fc.property(fc.string(), (text) => {
        if (isClockTime(text)) expect(text).toMatch(/^\d\d:\d\d$/);
      }),
    );
  });

  it('send exactly one of a day or an instant, the instant the reader’s clock shows (property)', () => {
    fc.assert(
      fc.property(
        fc.date({
          min: new Date('2000-01-01T00:00:00Z'),
          max: new Date('2099-12-31T00:00:00Z'),
          noInvalidDate: true,
        }),
        fc.option(fc.tuple(fc.integer({ min: 0, max: 23 }), fc.integer({ min: 0, max: 59 })), { nil: null }),
        (day, clock) => {
          const draft = {
            ...newActivity('u', 'task', day),
            subject: ' S ',
            time: clock === null ? '' : `${pad(clock[0])}:${pad(clock[1])}`,
          };
          expect(dueProblem(draft)).toBeNull();
          const fields = activityFields(draft);
          expect(fields.subject).toBe('S');
          expect('dueDate' in fields).toBe(clock === null);
          expect('dueAt' in fields).toBe(clock !== null);
          if (clock !== null) {
            const at = new Date(fields.dueAt ?? '');
            expect(localDay(at)).toBe(draft.date);
            expect([at.getHours(), at.getMinutes()]).toEqual(clock);
          }
        },
      ),
    );
  });

  it('name what is wrong with the day before the time, and link the record written on', () => {
    expect(dueProblem({ date: '2026-13-01', time: 'x' })).toBe('date');
    expect(dueProblem({ date: '2026-12-01', time: '9:30' })).toBe('time');
    expect(activityFields({ ...newActivity(null), subject: 's', date: '2026-01-02' })).toEqual({
      type: 'call',
      subject: 's',
      dueDate: '2026-01-02',
    });
    expect(linksOf({ type: 'deal', id: 'd' })).toEqual({ dealId: 'd' });
    expect(linksOf({ type: 'organisation', id: 'o' })).toEqual({ organisationId: 'o' });
  });
});
