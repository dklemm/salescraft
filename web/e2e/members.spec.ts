// The members journeys (R-5.1.3, R-4.5.10; docs/proposals/design-system.md §3.9): the owner invites a
// member restricted to one business line through the invite dialog, the invitee accepts in a browser
// of their own and sees only that line; the owner changes a member's access and role in the drawer;
// the owner revokes an invitation through its confirmation, and its link stops working. Each test
// makes its own lines and people, so they run side by side in the one workspace.
import { env } from './env';
import { expect, newEmail, newPassword, test } from './fixtures';
import { memberAction, memberOf, newLine, newName, switcherChoices, toast } from './app';

test('@cross the owner invites a member to one line in the dialog; they accept and see only that line', async ({
  owner,
  api,
  mailpit,
  newContext,
}) => {
  const line = await newLine(api, 'Consulting');
  const other = await newLine(api, 'Other');
  const email = newEmail('invitee');
  const name = newName('Invitee');

  await owner.goto('/members');
  await owner.getByRole('button', { name: 'Invite member' }).first().click();
  const dialog = owner.getByRole('dialog', { name: 'Invite someone' });
  await dialog.getByLabel('Email', { exact: true }).fill(email);
  await expect(dialog.getByRole('combobox', { name: 'Role' })).toHaveText('Member');
  await dialog.getByRole('radio', { name: 'Only selected business lines' }).click();
  await dialog.getByRole('checkbox', { name: line.name, exact: true }).click();
  await dialog.getByRole('button', { name: 'Send invitation' }).click();
  await expect(dialog).toBeHidden();
  await expect(toast(owner, `Invitation sent to ${email}.`)).toBeVisible();
  await expect(owner.getByRole('button', { name: `Revoke the invitation for ${email}` })).toBeVisible();

  const invitee = await newContext();
  await invitee.page.goto(await mailpit.link(email, '/accept-invite'));
  await expect(invitee.page.getByRole('heading', { name: 'Join the workspace' })).toBeVisible();
  await invitee.page.getByLabel('Your name', { exact: true }).fill(name);
  await invitee.page.getByLabel('Password', { exact: true }).fill(newPassword());
  await invitee.page.getByRole('button', { name: 'Accept invitation' }).click();
  await expect(invitee.page).toHaveURL(`${env.baseURL}/`);
  await expect(invitee.page.getByRole('heading', { level: 1, name: `Welcome, ${name}` })).toBeVisible();

  expect(await switcherChoices(invitee.page)).toEqual(['All lines', line.name]);
  // The owner sees every line, the other one too.
  expect(await switcherChoices(owner)).toContain(other.name);

  // The owner's list now has them as a member, the invitation gone.
  await owner.reload();
  await expect(owner.getByRole('row').filter({ hasText: email })).toContainText('Member');
  await expect(owner.getByRole('button', { name: `Revoke the invitation for ${email}` })).toBeHidden();
});

test("the owner changes a member's access, then their role, in the drawer", async ({
  owner,
  api,
  signedIn,
}) => {
  const first = await newLine(api, 'First');
  const second = await newLine(api, 'Second');
  const name = newName('Changed');
  const member = await signedIn({ role: 'member', lines: [first.id], name });

  await owner.goto('/members');
  await memberAction(owner, name, 'Change role and access');
  const drawer = owner.getByRole('dialog', { name: `Role and access for ${name}` });
  await expect(drawer.getByRole('checkbox', { name: first.name, exact: true })).toBeChecked();
  await drawer.getByRole('checkbox', { name: second.name, exact: true }).click();
  await drawer.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(drawer).toBeHidden();
  await expect(toast(owner, `Role and access saved for ${name}.`)).toBeVisible();
  expect((await memberOf(api, member.email)).access).toEqual({
    allLines: false,
    businessLines: expect.arrayContaining([first.id, second.id]) as unknown as string[],
  });

  await memberAction(owner, name, 'Change role and access');
  await drawer.getByRole('combobox', { name: 'Role' }).click();
  await owner.getByRole('option', { name: 'Admin', exact: true }).click();
  await expect(drawer.getByText('Owners and admins always have access to all business lines.')).toBeVisible();
  await drawer.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(drawer).toBeHidden();
  const changed = await memberOf(api, member.email);
  expect(changed.role).toBe('admin');
  expect(changed.access.allLines).toBe(true);
  await expect(owner.getByRole('row').filter({ hasText: member.email })).toContainText('Admin');
});

test('the owner revokes an invitation through the confirmation, and its link stops working', async ({
  owner,
  api,
  mailpit,
  newContext,
}) => {
  const email = newEmail('revoked');
  await api.command('invite.create', { email, role: 'member', allLines: true, businessLines: [] });
  const link = await mailpit.link(email, '/accept-invite');

  await owner.goto('/members');
  const revoke = owner.getByRole('button', { name: `Revoke the invitation for ${email}` });
  // Cancelling keeps it.
  await revoke.click();
  const confirm = owner.getByRole('alertdialog', { name: `Revoke the invitation for ${email}?` });
  await confirm.getByRole('button', { name: 'Cancel' }).click();
  await expect(confirm).toBeHidden();
  await expect(revoke).toBeFocused();

  await revoke.click();
  await confirm.getByRole('button', { name: 'Revoke invitation' }).click();
  await expect(confirm).toBeHidden();
  await expect(toast(owner, `Invitation for ${email} revoked.`)).toBeVisible();
  await expect(revoke).toBeHidden();
  const { invites } = await api.get<{ invites: { email: string }[] }>('/v1/invites');
  expect(invites.map((i) => i.email)).not.toContain(email);

  const invitee = await newContext();
  await invitee.page.goto(link);
  await invitee.page.getByLabel('Your name', { exact: true }).fill(newName('Too late'));
  await invitee.page.getByLabel('Password', { exact: true }).fill(newPassword());
  await invitee.page.getByRole('button', { name: 'Accept invitation' }).click();
  await expect(invitee.page.getByRole('alert')).toHaveText('This invitation was withdrawn.');
});
