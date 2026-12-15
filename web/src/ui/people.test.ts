// docs/SPEC.md §2: the `settings` permission is the owner's and the admin's.
import { displayName, mayConfigure } from './people';

describe('people', () => {
  it('names a person by name, or by email without one', () => {
    expect(displayName({ name: 'Ann', email: 'a@x.example' })).toBe('Ann');
    expect(displayName({ name: '', email: 'a@x.example' })).toBe('a@x.example');
  });

  it('lets owners and admins configure, never members', () => {
    expect(mayConfigure({ role: 'owner' })).toBe(true);
    expect(mayConfigure({ role: 'admin' })).toBe(true);
    expect(mayConfigure({ role: 'member' })).toBe(false);
  });
});
