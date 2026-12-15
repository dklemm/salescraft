// The close cross of dialogs, drawers and toasts. Drawn here, in lucide's grid and stroke (24 px, 2 px,
// round caps), because ui/base/Icon.tsx, the one place lucide is imported, does not export its `X` yet;
// when it does, this file goes and the overlays use Icon's (docs/tasks/design-system/04, "Built").

/** A cross, decorative: the button around it carries the name. */
export function CloseGlyph({ size = 16 }: { size?: number }) {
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
      <path d="M18 6 6 18" />
      <path d="m6 6 12 12" />
    </svg>
  );
}
