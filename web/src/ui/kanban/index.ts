// The kanban primitives of the design system (docs/proposals/design-system.md §3.2): a board of columns
// and cards, moved by pointer, keyboard or each card's menu; the pure placement rule; and optimistic
// moves with rollback. Only this folder imports dnd-kit, so a swap of the library touches it alone.
export { Board, type BoardProps, type DropZone, type KanbanColumn } from './Board';
export {
  dropTarget,
  locate,
  move,
  step,
  type BoardCard,
  type BoardColumn,
  type CardPlace,
  type MoveIntent,
  type Step,
} from './move';
export { useOptimisticMove, type OptimisticMove, type OptimisticMoveOptions } from './useOptimisticMove';
