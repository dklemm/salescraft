// The shell's icons: lucide's house, users, search and menu, drawn here in lucide's grid and stroke
// (24 px, 2 px, round caps) because ui/base/Icon.tsx, the one place lucide is imported, does not export
// them yet and lies outside the shell's task; when it does, this file goes and the shell uses Icon's
// (docs/tasks/design-system/08, "Built"; as ui/overlay/CloseGlyph.tsx). Decorative: what carries them
// names them.
import type { ReactNode } from 'react';

export type Glyph = (props: { size?: number }) => ReactNode;

function Svg({ size = 16, children }: { size?: number | undefined; children: ReactNode }) {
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
      {children}
    </svg>
  );
}

export const HomeGlyph: Glyph = ({ size }) => (
  <Svg size={size}>
    <path d="M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8" />
    <path d="M3 10a2 2 0 0 1 .709-1.528l7-5.999a2 2 0 0 1 2.582 0l7 5.999A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
  </Svg>
);

export const MembersGlyph: Glyph = ({ size }) => (
  <Svg size={size}>
    <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
    <circle cx="9" cy="7" r="4" />
    <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
    <path d="M16 3.13a4 4 0 0 1 0 7.75" />
  </Svg>
);

export const SearchGlyph: Glyph = ({ size }) => (
  <Svg size={size}>
    <circle cx="11" cy="11" r="8" />
    <path d="m21 21-4.3-4.3" />
  </Svg>
);

export const MenuGlyph: Glyph = ({ size }) => (
  <Svg size={size}>
    <path d="M4 12h16" />
    <path d="M4 6h16" />
    <path d="M4 18h16" />
  </Svg>
);
