import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';

import type { Me } from '../../api/client';
import { keys } from '../../api/queries';
import {
  fakeServer,
  json,
  LINE_A,
  LINE_B,
  LINE_OLD,
  me,
  member,
  problem,
  type FakeServer,
} from '../../test/fakeApi';
import { renderWith } from '../../test/render';
import { ToastProvider } from '../../ui/overlay';
import { Members } from './Members';

const olive = member('Olive', 'owner', undefined, 'user-olive');
const mia = member('Mia', 'member', { allLines: false, businessLines: [LINE_A.id] });
const invite = {
  id: 'inv-1',
  email: 'ivy@example.com',
  role: 'member' as const,
  access: { allLines: false, businessLines: [LINE_B.id] },
  createdAt: '2026-12-14T10:00:00Z',
  expiresAt: '2099-12-21T10:00:00Z',
};

function server(): FakeServer {
  return fakeServer({
    'GET /v1/members': json(200, { members: [olive, mia] }),
    'GET /v1/business-lines': json(200, { businessLines: [LINE_A, LINE_B] }),
    'GET /v1/invites': json(200, { invites: [invite] }),
    'POST /v1/commands/invite.create': (s) => json(200, { ...invite, id: 'inv-2', ...(s.body as object) }),
  });
}

/** The page as the shell shows it: with the toasts around it. */
function show(who: Me, s = server()) {
  const rendered = renderWith(
    <ToastProvider>
      <Members me={who} />
    </ToastProvider>,
    s.api,
    { path: '/members' },
  );
  return Object.assign(s, { client: rendered.client });
}

/** The body rows of the table in a section (the header row left out). */
async function rowsOf(section: string) {
  const region = await screen.findByRole('region', { name: section });
  const table = within(region).getByRole('table', { name: section });
  await waitFor(() => {
    expect(table).not.toHaveAttribute('aria-busy');
  });
  return within(table).getAllByRole('row').slice(1);
}

/** The toasts shown so far, as their text. */
function toasts() {
  const region = screen.getByRole('region', { name: 'Notifications (F8)' });
  return within(region)
    .queryAllByRole('listitem')
    .map((toast) => toast.textContent);
}

async function choose(user: UserEvent, scope: HTMLElement, field: string, option: string) {
  await user.click(within(scope).getByRole('combobox', { name: field }));
  await user.click(await screen.findByRole('option', { name: option }));
}

async function openInvite(email: string) {
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Invite member' }));
  const dialog = await screen.findByRole('dialog', { name: 'Invite someone' });
  await user.type(within(dialog).getByRole('textbox', { name: 'Email' }), email);
  return { user, dialog };
}

// R-5.1.3: the members page.
describe('Members', () => {
  it('has a page header, and lists the members with their role and business lines in a table', async () => {
    show(me('owner'));
    expect(screen.getByRole('heading', { level: 1, name: 'Members' })).toBeInTheDocument();
    const rows = await rowsOf('Team');
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent('Olive');
    expect(rows[0]).toHaveTextContent('(you)');
    expect(rows[0]).toHaveTextContent('Owner');
    expect(rows[0]).toHaveTextContent('All business lines');
    expect(rows[1]).toHaveTextContent('Mia');
    expect(rows[1]).toHaveTextContent('mia@example.com');
    expect(rows[1]).toHaveTextContent('Member');
    await waitFor(() => {
      expect(rows[1]).toHaveTextContent('Consulting');
    });
    // Each cell is named by its column (the stacked cards at phone width show it).
    expect(within(rows[1] ?? document.body).getAllByRole('cell')[3]).toHaveTextContent('Business lines');
  });

  it('lets an admin invite someone with access to all lines, in a dialog', async () => {
    const s = show(me('admin'));
    const { user, dialog } = await openInvite('nina@example.com');
    // Admins cannot give the owner role (R-4.5.12).
    await user.click(within(dialog).getByRole('combobox', { name: 'Role' }));
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['Admin', 'Member']);
    await user.keyboard('{Escape}');
    expect(
      within(dialog).getByRole('radio', { name: 'All business lines, including future ones' }),
    ).toBeChecked();
    await user.click(within(dialog).getByRole('button', { name: 'Send invitation' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(toasts()).toEqual([expect.stringContaining('Invitation sent to nina@example.com.')]);
    expect(s.to('POST /v1/commands/invite.create').map((r) => r.body)).toEqual([
      { email: 'nina@example.com', role: 'member', allLines: true },
    ]);
    // The focus goes back to the button that opened the dialog.
    expect(screen.getByRole('button', { name: 'Invite member' })).toHaveFocus();
  });

  it('lets an admin invite someone to chosen lines only', async () => {
    const s = show(me('admin'));
    const { user, dialog } = await openInvite('nina@example.com');
    await user.click(within(dialog).getByRole('radio', { name: 'Only selected business lines' }));
    await user.click(await within(dialog).findByRole('checkbox', { name: 'Product X' }));
    await user.click(within(dialog).getByRole('button', { name: 'Send invitation' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/invite.create')).toHaveLength(1);
    });
    expect(s.to('POST /v1/commands/invite.create').map((r) => r.body)).toEqual([
      { email: 'nina@example.com', role: 'member', allLines: false, businessLines: [LINE_B.id] },
    ]);
  });

  it('invites admins with all lines, whatever was chosen', async () => {
    const s = show(me('owner'));
    const { user, dialog } = await openInvite('ada@example.com');
    await user.click(within(dialog).getByRole('radio', { name: 'Only selected business lines' }));
    await choose(user, dialog, 'Role', 'Admin');
    expect(
      within(dialog).getByText('Owners and admins always have access to all business lines.'),
    ).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Send invitation' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/invite.create')).toHaveLength(1);
    });
    expect(s.to('POST /v1/commands/invite.create')[0]?.body).toEqual({
      email: 'ada@example.com',
      role: 'admin',
      allLines: true,
    });
  });

  // Closing while the invitation is on its way would hide its outcome (R-5.1.3): the dialog stays open,
  // its Cancel disabled, until the server answers (review finding web#1).
  it('stays open while the invitation is on its way, and says when it was sent', async () => {
    const s = show(me('owner'));
    let answer: (r: Response) => void = () => undefined;
    s.on('POST /v1/commands/invite.create', () => new Promise<Response>((resolve) => (answer = resolve)));
    const { user, dialog } = await openInvite('nina@example.com');
    await user.click(within(dialog).getByRole('button', { name: 'Send invitation' }));
    await waitFor(() => {
      expect(s.to('POST /v1/commands/invite.create')).toHaveLength(1);
    });
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toBeDisabled();
    await user.keyboard('{Escape}');
    await user.click(within(dialog).getByRole('button', { name: 'Close' }));
    expect(screen.getByRole('dialog', { name: 'Invite someone' })).toBeInTheDocument();
    answer(json(200, { ...invite, id: 'inv-2', email: 'nina@example.com' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(toasts()).toEqual([expect.stringContaining('Invitation sent to nina@example.com.')]);
  });

  it('says in the dialog when the invitee is a member already, and starts afresh when reopened', async () => {
    const s = server();
    s.on('POST /v1/commands/invite.create', problem(409, 'already_member'));
    show(me('owner'), s);
    const { user, dialog } = await openInvite('mia@example.com');
    await user.click(within(dialog).getByRole('button', { name: 'Send invitation' }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'mia@example.com is already a member.',
    );
    expect(toasts()).toEqual([]);
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    await user.click(screen.getByRole('button', { name: 'Invite member' }));
    const again = await screen.findByRole('dialog', { name: 'Invite someone' });
    expect(within(again).getByRole('textbox', { name: 'Email' })).toHaveValue('');
    expect(within(again).queryByRole('alert')).not.toBeInTheDocument();
  });

  // R-5.1.3: a role and access change is one membership.change, sent with the version read when the
  // editor opened (If-Match). It replaced the change_role-then-change_access pair, which could leave a
  // demoted member with all lines (assumed 2026-12-14, not confirmed; review finding web#2).
  const CHANGE = 'POST /v1/commands/membership.change';

  async function edit(name: string) {
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: `Actions for ${name}` }));
    await user.click(await screen.findByRole('menuitem', { name: 'Change role and access' }));
    return { user, editor: await screen.findByRole('dialog', { name: `Role and access for ${name}` }) };
  }

  async function closed() {
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
  }

  it("changes a member's access with the version read, in a drawer", async () => {
    const s = show(me('owner'));
    s.on(CHANGE, json(200, { ...mia, version: 4 }));
    const { user, editor } = await edit('Mia');
    await user.click(within(editor).getByRole('checkbox', { name: 'Product X' }));
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await closed();
    const sent = s.to(CHANGE);
    expect(sent.map((r) => r.body)).toEqual([
      { membershipId: mia.id, role: 'member', allLines: false, businessLines: [LINE_A.id, LINE_B.id] },
    ]);
    expect(sent[0]?.headers.get('If-Match')).toBe('"3"');
    expect(toasts()).toEqual([expect.stringContaining('Role and access saved for Mia.')]);
    // The focus goes back to the row's actions button.
    expect(screen.getByRole('button', { name: 'Actions for Mia' })).toHaveFocus();
  });

  // An archived line in a member's access is named, and can be unticked but is never offered to grant
  // (assumed 2026-12-14, not confirmed; docs/assumptions/crm-core.md, review finding web#1).
  describe('with an archived line', () => {
    const leo = member('Leo', 'member', { allLines: false, businessLines: [LINE_A.id, LINE_OLD.id] });
    function withArchived(): FakeServer {
      const s = server();
      s.on('GET /v1/members', json(200, { members: [olive, mia, leo] }));
      s.on('GET /v1/business-lines', (sent) =>
        json(200, {
          businessLines:
            sent.query.get('archived') === 'true' ? [LINE_A, LINE_B, LINE_OLD] : [LINE_A, LINE_B],
        }),
      );
      s.on(CHANGE, json(200, { ...leo, version: 4 }));
      return s;
    }

    it('names the archived line in the list', async () => {
      show(me('owner'), withArchived());
      const rows = await rowsOf('Team');
      await waitFor(() => {
        expect(rows[2]).toHaveTextContent('Consulting and Training');
      });
    });

    it('lets the archived line be unticked, and keeps it listed', async () => {
      const s = show(me('owner'), withArchived());
      const { user, editor } = await edit('Leo');
      const old = await within(editor).findByRole('checkbox', { name: 'Training (archived)' });
      expect(old).toBeChecked();
      await user.click(old);
      expect(within(editor).getByRole('checkbox', { name: 'Training (archived)' })).not.toBeChecked();
      await user.click(within(editor).getByRole('button', { name: 'Save' }));
      await waitFor(() => {
        expect(s.to(CHANGE)).toHaveLength(1);
      });
      expect(s.to(CHANGE)[0]?.body).toEqual({
        membershipId: leo.id,
        role: 'member',
        allLines: false,
        businessLines: [LINE_A.id],
      });
    });

    it('never offers the archived line to a member without it, nor in an invitation', async () => {
      show(me('owner'), withArchived());
      const { user, editor } = await edit('Mia');
      await within(editor).findByRole('checkbox', { name: 'Product X' });
      expect(within(editor).queryByRole('checkbox', { name: /Training/ })).not.toBeInTheDocument();
      await user.click(within(editor).getByRole('button', { name: 'Cancel' }));
      await closed();
      const { user: again, dialog } = await openInvite('nina@example.com');
      await again.click(within(dialog).getByRole('radio', { name: 'Only selected business lines' }));
      await within(dialog).findByRole('checkbox', { name: 'Product X' });
      expect(within(dialog).queryByRole('checkbox', { name: /Training/ })).not.toBeInTheDocument();
    });
  });

  it('makes a member an admin, with all lines', async () => {
    const s = show(me('owner'));
    s.on(CHANGE, json(200, { ...mia, role: 'admin', version: 4 }));
    const { user, editor } = await edit('Mia');
    await choose(user, editor, 'Role', 'Admin');
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(s.to(CHANGE)).toHaveLength(1);
    });
    expect(s.to(CHANGE)[0]?.body).toEqual({ membershipId: mia.id, role: 'admin', allLines: true });
    expect(s.to(CHANGE)[0]?.headers.get('If-Match')).toBe('"3"');
  });

  it('demotes an admin and restricts them in one command', async () => {
    const s = server();
    const ada = member('Ada', 'admin');
    s.on('GET /v1/members', json(200, { members: [olive, ada] }));
    s.on(CHANGE, json(200, { ...ada, role: 'member', version: 4 }));
    show(me('owner'), s);
    const { user, editor } = await edit('Ada');
    await choose(user, editor, 'Role', 'Member');
    await user.click(within(editor).getByRole('radio', { name: 'Only selected business lines' }));
    await user.click(within(editor).getByRole('checkbox', { name: 'Consulting' }));
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await closed();
    const sent = s.to(CHANGE);
    expect(sent.map((r) => r.body)).toEqual([
      { membershipId: ada.id, role: 'member', allLines: false, businessLines: [LINE_A.id] },
    ]);
    expect(sent[0]?.headers.get('If-Match')).toBe('"3"');
  });

  it('stays open while the change is on its way, and says when it was saved', async () => {
    const s = show(me('owner'));
    let answer: (r: Response) => void = () => undefined;
    s.on(CHANGE, () => new Promise<Response>((resolve) => (answer = resolve)));
    const { user, editor } = await edit('Mia');
    await user.click(within(editor).getByRole('checkbox', { name: 'Product X' }));
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(s.to(CHANGE)).toHaveLength(1);
    });
    expect(within(editor).getByRole('button', { name: 'Cancel' })).toBeDisabled();
    await user.keyboard('{Escape}');
    await user.click(within(editor).getByRole('button', { name: 'Close' }));
    expect(screen.getByRole('dialog', { name: 'Role and access for Mia' })).toBeInTheDocument();
    answer(json(200, { ...mia, version: 4 }));
    await closed();
    expect(toasts()).toEqual([expect.stringContaining('Role and access saved for Mia.')]);
  });

  it('sends nothing, and says nothing, when nothing changed', async () => {
    const s = show(me('owner'));
    const { user, editor } = await edit('Mia');
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await closed();
    expect(s.to(CHANGE)).toEqual([]);
    expect(toasts()).toEqual([]);
  });

  // Regression (review finding web#1): a refetch of the list while the editor is open must not
  // change the version sent, or someone else's change would be overwritten without a 409.
  it('sends the version read when the editor opened, after a refetch', async () => {
    const s = show(me('owner'));
    s.on(CHANGE, problem(409, 'version_conflict'));
    const { user, editor } = await edit('Mia');
    s.on('GET /v1/members', json(200, { members: [olive, { ...mia, role: 'admin', version: 4 }] }));
    await s.client.refetchQueries({ queryKey: keys.members });
    await waitFor(() => {
      expect(s.to('GET /v1/members')).toHaveLength(2);
    });
    await user.click(within(editor).getByRole('checkbox', { name: 'Product X' }));
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    expect(await within(editor).findByRole('alert')).toHaveTextContent(
      'Someone else changed this in the meantime. Reload the page and try again.',
    );
    const sent = s.to(CHANGE);
    expect(sent[0]?.headers.get('If-Match')).toBe('"3"');
    expect(sent[0]?.body).toMatchObject({ role: 'member' });
  });

  it('reads who is signed in again after a change (it may be their own role)', async () => {
    const s = show(me('owner'));
    s.client.setQueryData(keys.me, me('owner'));
    s.on(CHANGE, json(200, { ...olive, role: 'admin', version: 4 }));
    const { user, editor } = await edit('Olive');
    await choose(user, editor, 'Role', 'Admin');
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(s.client.getQueryState(keys.me)?.isInvalidated).toBe(true);
    });
  });

  it("shows the server's refusal of a change in the drawer, which stays open", async () => {
    const s = show(me('owner'));
    s.on(CHANGE, problem(409, 'last_owner'));
    const { user, editor } = await edit('Olive');
    await choose(user, editor, 'Role', 'Member');
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    expect(await within(editor).findByRole('alert')).toHaveTextContent(
      'A workspace needs at least one owner.',
    );
    expect(toasts()).toEqual([]);
    await user.click(within(editor).getByRole('button', { name: 'Cancel' }));
    await closed();
  });

  it('says when the change is not allowed', async () => {
    const s = show(me('admin'));
    s.on(CHANGE, problem(403, 'forbidden'));
    const { user, editor } = await edit('Mia');
    await choose(user, editor, 'Role', 'Admin');
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    expect(await within(editor).findByRole('alert')).toHaveTextContent(
      "You don't have permission to do that.",
    );
  });

  const REVOKE = 'POST /v1/commands/invite.revoke';

  it('lists open invitations and revokes one after asking', async () => {
    const s = show(me('admin'));
    s.on(REVOKE, json(200, { ...invite, revokedAt: '2026-12-14T11:00:00Z' }));
    const [row] = await rowsOf('Open invitations');
    expect(row).toHaveTextContent('ivy@example.com');
    expect(row).toHaveTextContent('Product X');
    expect(row).toHaveTextContent('Dec 21, 2099');
    s.on('GET /v1/invites', json(200, { invites: [] }));
    const user = userEvent.setup();
    await user.click(
      within(row ?? document.body).getByRole('button', { name: 'Revoke the invitation for ivy@example.com' }),
    );
    const confirm = await screen.findByRole('alertdialog', {
      name: 'Revoke the invitation for ivy@example.com?',
    });
    // The focus starts on Cancel; nothing is sent until the action is confirmed.
    expect(within(confirm).getByRole('button', { name: 'Cancel' })).toHaveFocus();
    expect(s.to(REVOKE)).toEqual([]);
    await user.click(within(confirm).getByRole('button', { name: 'Revoke invitation' }));
    await waitFor(() => {
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    });
    expect(toasts()).toEqual([expect.stringContaining('Invitation for ivy@example.com revoked.')]);
    expect(s.to(REVOKE).map((r) => r.body)).toEqual([{ inviteId: 'inv-1' }]);
    const open = screen.getByRole('region', { name: 'Open invitations' });
    expect(await within(open).findByText('No open invitations.')).toBeInTheDocument();
  });

  it('keeps the confirmation open with the reason when a revoke is refused', async () => {
    const s = show(me('owner'));
    s.on(REVOKE, problem(409, 'invite_accepted'));
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole('button', { name: 'Revoke the invitation for ivy@example.com' }),
    );
    const confirm = await screen.findByRole('alertdialog');
    await user.click(within(confirm).getByRole('button', { name: 'Revoke invitation' }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent('This invitation is no longer open.');
    expect(toasts()).toEqual([]);
    // Asked again, it starts without the last refusal.
    await user.click(within(confirm).getByRole('button', { name: 'Cancel' }));
    await user.click(screen.getByRole('button', { name: 'Revoke the invitation for ivy@example.com' }));
    expect(within(await screen.findByRole('alertdialog')).queryByRole('alert')).not.toBeInTheDocument();
  });

  it('does not revoke when the question is cancelled', async () => {
    const s = show(me('owner'));
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole('button', { name: 'Revoke the invitation for ivy@example.com' }),
    );
    await user.keyboard('{Escape}');
    await waitFor(() => {
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    });
    expect(s.to(REVOKE)).toEqual([]);
  });

  it('marks expired invitations', async () => {
    const s = server();
    s.on('GET /v1/invites', json(200, { invites: [{ ...invite, expiresAt: '2020-01-01T00:00:00Z' }] }));
    show(me('owner'), s);
    const [row] = await rowsOf('Open invitations');
    expect(row).toHaveTextContent('Expired');
  });

  it("doesn't show members the admin actions", async () => {
    const s = show(me('member', { id: mia.userId, name: 'Mia', email: 'mia@example.com' }));
    expect(await rowsOf('Team')).toHaveLength(2);
    expect(screen.queryByRole('button', { name: 'Invite member' })).not.toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Open invitations' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Actions for/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Revoke/ })).not.toBeInTheDocument();
    // Members never ask for the invites (owners and admins only).
    expect(s.to('GET /v1/invites')).toEqual([]);
  });

  it("names lines a member can't see by their number", async () => {
    const s = server();
    s.on('GET /v1/business-lines', json(200, { businessLines: [LINE_A] }));
    s.on(
      'GET /v1/members',
      json(200, {
        members: [member('Rob', 'member', { allLines: false, businessLines: [LINE_A.id, LINE_B.id] })],
      }),
    );
    show(me('member'), s);
    expect(await screen.findByText('2 business lines')).toBeInTheDocument();
  });

  it("doesn't let an admin change an owner, nor revoke an owner's invitation", async () => {
    const s = server();
    s.on('GET /v1/invites', json(200, { invites: [{ ...invite, role: 'owner' }] }));
    show(me('admin'), s);
    await screen.findByRole('button', { name: 'Actions for Mia' });
    expect(screen.queryByRole('button', { name: 'Actions for Olive' })).not.toBeInTheDocument();
    await rowsOf('Open invitations');
    expect(screen.queryByRole('button', { name: /Revoke/ })).not.toBeInTheDocument();
  });

  describe('alone in the workspace', () => {
    function alone(): FakeServer {
      const s = server();
      s.on('GET /v1/members', json(200, { members: [olive] }));
      s.on('GET /v1/invites', json(200, { invites: [] }));
      return s;
    }

    it('invites the team from the empty state', async () => {
      show(me('owner', { id: olive.userId, name: 'Olive', email: olive.email }), alone());
      const empty = await screen.findByRole('heading', { name: "It's just you so far" });
      const section = empty.closest('section') ?? document.body;
      expect(section).toHaveTextContent('Each of them gets an email with a link to join.');
      await userEvent.setup().click(within(section).getByRole('button', { name: 'Invite member' }));
      expect(await screen.findByRole('dialog', { name: 'Invite someone' })).toBeInTheDocument();
    });

    it('is not offered to a member, who cannot invite', async () => {
      const s = alone();
      s.on('GET /v1/members', json(200, { members: [mia] }));
      show(me('member', { id: mia.userId, name: 'Mia', email: 'mia@example.com' }), s);
      await rowsOf('Team');
      expect(screen.queryByRole('heading', { name: "It's just you so far" })).not.toBeInTheDocument();
    });

    it('is not shown once there is someone else', async () => {
      show(me('owner', { id: olive.userId, name: 'Olive', email: olive.email }));
      await rowsOf('Team');
      expect(screen.queryByRole('heading', { name: "It's just you so far" })).not.toBeInTheDocument();
    });
  });
});
