/** How a person is named on screen: their name, or their email when they gave none. */
export function displayName({ name, email }: { name: string; email: string }): string {
  return name === '' ? email : name;
}
