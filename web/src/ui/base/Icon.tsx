// The icons the app uses, one place to swap the set (docs/proposals/design-system.md §3.2): lucide-react,
// imported nowhere else. An icon is decorative (aria-hidden) unless given an accessible name; an icon that
// carries meaning on its own sits in an IconButton or beside text that says it.
export type { LucideIcon as IconType, LucideProps as IconProps } from 'lucide-react';
export {
  Check,
  ChevronDown,
  ChevronUp,
  CircleAlert,
  Ellipsis,
  Eye,
  EyeOff,
  ListChecks,
  LoaderCircle,
  Minus,
  User,
} from 'lucide-react';
