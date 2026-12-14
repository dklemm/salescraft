import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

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

function show(who: Me, s = server()) {
  renderWith(<Members me={who} />, s.api, { path: '/members' });
  return s;
}

async function fillInvite(email: string) {
  const user = userEvent.setup();
  const form = screen.getByRole('region', { name: 'Invite someone' });
  await user.type(within(form).getByLabelText('Email'), email);
  return { user, form };
}

// R-5.1.3: the members page.
describe('Members', () => {
  it('lists the members with their role and business lines', async () => {
    show(me('owner'));
    const team = await screen.findByRole('region', { name: 'Team' });
    const rows = await within(team).findAllByRole('listitem');
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent('Olive');
    expect(rows[0]).toHaveTextContent('(you)');
    expect(rows[0]).toHaveTextContent('Owner');
    expect(rows[0]).toHaveTextContent('All business lines');
    expect(rows[1]).toHaveTextContent('Mia');
    expect(rows[1]).toHaveTextContent('Member');
    expect(rows[1]).toHaveTextContent('Consulting');
  });

  it('lets an admin invite someone with access to all lines', async () => {
    const s = show(me('admin'));
    const { user, form } = await fillInvite('nina@example.com');
    // Admins cannot give the owner role (R-4.5.12).
    expect(within(form).queryByRole('option', { name: 'Owner' })).not.toBeInTheDocument();
    expect(within(form).getByLabelText('All business lines, including future ones')).toBeChecked();
    await user.click(within(form).getByRole('button', { name: 'Send invitation' }));
    expect(await within(form).findByRole('status')).toHaveTextContent('Invitation sent to nina@example.com.');
    expect(s.to('POST /v1/commands/invite.create').map((r) => r.body)).toEqual([
      { email: 'nina@example.com', role: 'member', allLines: true },
    ]);
  });

  it('lets an admin invite someone to chosen lines only', async () => {
    const s = show(me('admin'));
    const { user, form } = await fillInvite('nina@example.com');
    await user.click(within(form).getByLabelText('Only selected business lines'));
    await user.click(await within(form).findByLabelText('Product X'));
    await user.click(within(form).getByRole('button', { name: 'Send invitation' }));
    await within(form).findByRole('status');
    expect(s.to('POST /v1/commands/invite.create').map((r) => r.body)).toEqual([
      { email: 'nina@example.com', role: 'member', allLines: false, businessLines: [LINE_B.id] },
    ]);
  });

  it('invites admins with all lines, whatever was chosen', async () => {
    const s = show(me('owner'));
    const { user, form } = await fillInvite('ada@example.com');
    await user.click(within(form).getByLabelText('Only selected business lines'));
    await user.selectOptions(within(form).getByLabelText('Role'), 'admin');
    expect(
      within(form).getByText('Owners and admins always have access to all business lines.'),
    ).toBeInTheDocument();
    await user.click(within(form).getByRole('button', { name: 'Send invitation' }));
    await within(form).findByRole('status');
    expect(s.to('POST /v1/commands/invite.create')[0]?.body).toEqual({
      email: 'ada@example.com',
      role: 'admin',
      allLines: true,
    });
  });

  it('says when the invitee is a member already', async () => {
    const s = server();
    s.on('POST /v1/commands/invite.create', problem(409, 'already_member'));
    show(me('owner'), s);
    const { user, form } = await fillInvite('mia@example.com');
    await user.click(within(form).getByRole('button', { name: 'Send invitation' }));
    expect(await within(form).findByRole('alert')).toHaveTextContent('mia@example.com is already a member.');
  });

  // R-5.1.3: a role and access change is one membership.change, sent with the version read when the
  // editor opened (If-Match). It replaced the change_role-then-change_access pair, which could leave a
  // demoted member with all lines (assumed 2026-12-14, not confirmed; review finding web#2).
  const CHANGE = 'POST /v1/commands/membership.change';

  async function edit(name: string) {
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: `Edit ${name}` }));
    return { user, editor: screen.getByRole('form', { name: `Role and access for ${name}` }) };
  }

  it("changes a member's access with the version read", async () => {
    const s = show(me('owner'));
    s.on(CHANGE, json(200, { ...mia, version: 4 }));
    const { user, editor } = await edit('Mia');
    await user.click(within(editor).getByLabelText('Product X'));
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('form')).not.toBeInTheDocument();
    });
    const sent = s.to(CHANGE);
    expect(sent.map((r) => r.body)).toEqual([
      { membershipId: mia.id, role: 'member', allLines: false, businessLines: [LINE_A.id, LINE_B.id] },
    ]);
    expect(sent[0]?.headers.get('If-Match')).toBe('"3"');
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
      const team = await screen.findByRole('region', { name: 'Team' });
      await waitFor(() => {
        expect(within(team).getAllByRole('listitem')[2]).toHaveTextContent('Consulting and Training');
      });
    });

    it('lets the archived line be unticked, and keeps it listed', async () => {
      const s = show(me('owner'), withArchived());
      const { user, editor } = await edit('Leo');
      const old = await within(editor).findByLabelText('Training (archived)');
      expect(old).toBeChecked();
      await user.click(old);
      expect(within(editor).getByLabelText('Training (archived)')).not.toBeChecked();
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
      await within(editor).findByLabelText('Product X');
      expect(within(editor).queryByLabelText(/Training/)).not.toBeInTheDocument();
      const form = screen.getByRole('region', { name: 'Invite someone' });
      await user.click(within(form).getByLabelText('Only selected business lines'));
      await within(form).findByLabelText('Product X');
      expect(within(form).queryByLabelText(/Training/)).not.toBeInTheDocument();
    });
  });

  it('makes a member an admin, with all lines', async () => {
    const s = show(me('owner'));
    s.on(CHANGE, json(200, { ...mia, role: 'admin', version: 4 }));
    const { user, editor } = await edit('Mia');
    await user.selectOptions(within(editor).getByRole('combobox'), 'admin');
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
    await user.selectOptions(within(editor).getByRole('combobox'), 'member');
    await user.click(within(editor).getByLabelText('Only selected business lines'));
    await user.click(within(editor).getByLabelText('Consulting'));
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('form')).not.toBeInTheDocument();
    });
    const sent = s.to(CHANGE);
    expect(sent.map((r) => r.body)).toEqual([
      { membershipId: ada.id, role: 'member', allLines: false, businessLines: [LINE_A.id] },
    ]);
    expect(sent[0]?.headers.get('If-Match')).toBe('"3"');
  });

  it('sends nothing when nothing changed', async () => {
    const s = show(me('owner'));
    const { user, editor } = await edit('Mia');
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('form')).not.toBeInTheDocument();
    });
    expect(s.to(CHANGE)).toEqual([]);
  });

  // Regression (review finding web#1): a refetch of the list while the editor is open must not
  // change the version sent, or someone else's change would be overwritten without a 409.
  it('sends the version read when the editor opened, after a refetch', async () => {
    const s = server();
    const { client } = renderWith(<Members me={me('owner')} />, s.api, { path: '/members' });
    s.on(CHANGE, problem(409, 'version_conflict'));
    const { user, editor } = await edit('Mia');
    s.on('GET /v1/members', json(200, { members: [olive, { ...mia, role: 'admin', version: 4 }] }));
    await client.refetchQueries({ queryKey: keys.members });
    await waitFor(() => {
      expect(s.to('GET /v1/members')).toHaveLength(2);
    });
    await user.click(within(editor).getByLabelText('Product X'));
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    expect(await within(editor).findByRole('alert')).toHaveTextContent(
      'Someone else changed this in the meantime. Reload the page and try again.',
    );
    const sent = s.to(CHANGE);
    expect(sent[0]?.headers.get('If-Match')).toBe('"3"');
    expect(sent[0]?.body).toMatchObject({ role: 'member' });
  });

  it('reads who is signed in again after a change (it may be their own role)', async () => {
    const s = server();
    const { client } = renderWith(<Members me={me('owner')} />, s.api, { path: '/members' });
    client.setQueryData(keys.me, me('owner'));
    s.on(CHANGE, json(200, { ...olive, role: 'admin', version: 4 }));
    const { user, editor } = await edit('Olive');
    await user.selectOptions(within(editor).getByRole('combobox'), 'admin');
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(client.getQueryState(keys.me)?.isInvalidated).toBe(true);
    });
  });

  it("shows the server's refusal of a change", async () => {
    const s = show(me('owner'));
    s.on(CHANGE, problem(409, 'last_owner'));
    const { user, editor } = await edit('Olive');
    await user.selectOptions(within(editor).getByRole('combobox'), 'member');
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    expect(await within(editor).findByRole('alert')).toHaveTextContent(
      'A workspace needs at least one owner.',
    );
    await user.click(within(editor).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('form')).not.toBeInTheDocument();
  });

  it('says when the change is not allowed', async () => {
    const s = show(me('admin'));
    s.on(CHANGE, problem(403, 'forbidden'));
    const { user, editor } = await edit('Mia');
    await user.selectOptions(within(editor).getByRole('combobox'), 'admin');
    await user.click(within(editor).getByRole('button', { name: 'Save' }));
    expect(await within(editor).findByRole('alert')).toHaveTextContent(
      "You don't have permission to do that.",
    );
  });

  it('lists open invitations and revokes one', async () => {
    const s = show(me('admin'));
    s.on('POST /v1/commands/invite.revoke', json(200, { ...invite, revokedAt: '2026-12-14T11:00:00Z' }));
    const open = await screen.findByRole('region', { name: 'Open invitations' });
    const row = await within(open).findByRole('listitem');
    expect(row).toHaveTextContent('ivy@example.com');
    expect(row).toHaveTextContent('Product X');
    expect(row).toHaveTextContent('Expires Dec 21, 2099');
    s.on('GET /v1/invites', json(200, { invites: [] }));
    await userEvent
      .setup()
      .click(within(row).getByRole('button', { name: 'Revoke the invitation for ivy@example.com' }));
    expect(await within(open).findByRole('status')).toHaveTextContent(
      'Invitation for ivy@example.com revoked.',
    );
    expect(s.to('POST /v1/commands/invite.revoke')[0]?.body).toEqual({ inviteId: 'inv-1' });
    expect(await within(open).findByText('No open invitations.')).toBeInTheDocument();
  });

  it('marks expired invitations', async () => {
    const s = server();
    s.on('GET /v1/invites', json(200, { invites: [{ ...invite, expiresAt: '2020-01-01T00:00:00Z' }] }));
    show(me('owner'), s);
    expect(await screen.findByText('Expired')).toBeInTheDocument();
  });

  it("doesn't show members the admin actions", async () => {
    const s = show(me('member', { id: mia.userId, name: 'Mia', email: 'mia@example.com' }));
    const team = await screen.findByRole('region', { name: 'Team' });
    expect(await within(team).findAllByRole('listitem')).toHaveLength(2);
    expect(screen.queryByRole('region', { name: 'Invite someone' })).not.toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Open invitations' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Edit/ })).not.toBeInTheDocument();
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

  it("doesn't let an admin change an owner", async () => {
    show(me('admin'));
    await screen.findByRole('button', { name: 'Edit Mia' });
    expect(screen.queryByRole('button', { name: 'Edit Olive' })).not.toBeInTheDocument();
  });
});
