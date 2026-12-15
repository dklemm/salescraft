// The overlays and feedback of the design system (docs/proposals/design-system.md §3.2): dialogs,
// confirmations, drawers, popovers, menus, tooltips and toasts. Modal ones lock the page's scroll with a
// <style> element the page's CSP nonce allows (docs/SPEC.md R-4.2.3).
export { Confirm, type ConfirmProps } from './Confirm';
export {
  Dialog,
  DialogClose,
  Drawer,
  type DialogProps,
  type DialogSize,
  type DrawerProps,
  type DrawerSide,
} from './Dialog';
export {
  Menu,
  MenuCheckboxItem,
  MenuItem,
  MenuLabel,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  MenuSub,
  type MenuItemProps,
  type MenuProps,
} from './Menu';
export { Popover, type PopoverProps } from './Popover';
export { ToastProvider, useToast, type Toaster, type ToastOptions, type ToastTone } from './Toast';
export { Tooltip, type TooltipProps } from './Tooltip';
