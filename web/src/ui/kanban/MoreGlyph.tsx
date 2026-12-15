// The "more" dots of a card's menu button. Drawn here, in lucide's grid and stroke (24 px, 2 px, round
// caps), because ui/base/Icon.tsx, the one place lucide is imported, does not export its `Ellipsis`
// yet; when it does, this file goes and the card uses Icon's (docs/tasks/design-system/06, "Built").

/** Three dots in a row, decorative: the button around it carries the name. */
export function MoreGlyph({ size = 16 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      <circle cx="12" cy="12" r="1" />
      <circle cx="19" cy="12" r="1" />
      <circle cx="5" cy="12" r="1" />
    </svg>
  );
}
