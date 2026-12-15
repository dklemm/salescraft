import { createContext, useContext, useId, type ReactNode } from 'react';

import { cx } from './cx';
import styles from './FormField.module.css';
import { CircleAlert } from './Icon';

/** What a field gives the one control inside it. */
interface FieldContext {
  id: string;
  describedBy: string | undefined;
  invalid: boolean;
}

const Field = createContext<FieldContext | null>(null);

interface FormFieldProps {
  /** The visible label, tied to the control. */
  label: ReactNode;
  /** A line under the control that explains it. */
  hint?: ReactNode;
  /** What is wrong with the value: shown under the control, which is then marked invalid. */
  error?: ReactNode;
  /** One control: TextInput, PasswordInput, Textarea or Select (they pick up the field's wiring). */
  children: ReactNode;
  className?: string | undefined;
}

/**
 * A labelled control with an optional hint and error. The control gets the label's id, is described by
 * the hint and the error (aria-describedby) and is aria-invalid while there is an error.
 */
export function FormField({ label, hint, error, children, className }: FormFieldProps) {
  const id = useId();
  const hintId = `${id}-hint`;
  const errorId = `${id}-error`;
  const hasHint = hint !== undefined && hint !== null && hint !== false;
  const hasError = error !== undefined && error !== null && error !== false;
  const describedBy = [hasHint && hintId, hasError && errorId].filter(Boolean).join(' ') || undefined;
  return (
    <div className={cx(styles['field'], className)}>
      <label className={styles['label']} htmlFor={id}>
        {label}
      </label>
      <Field.Provider value={{ id, describedBy, invalid: hasError }}>{children}</Field.Provider>
      {hasHint ? (
        <p className={styles['hint']} id={hintId}>
          {hint}
        </p>
      ) : null}
      {hasError ? (
        <p className={styles['error']} id={errorId}>
          <CircleAlert size={14} />
          <span>{error}</span>
        </p>
      ) : null}
    </div>
  );
}

interface ControlProps {
  id?: string | undefined;
  'aria-describedby'?: string | undefined;
  'aria-invalid'?: boolean | 'true' | 'false' | 'grammar' | 'spelling' | undefined;
}

/**
 * The control's id (the field's), description (the caller's and the field's) and validity, inside a
 * FormField. Outside a field, the caller's alone.
 */
export function useFieldControl<P extends ControlProps>(props: P): P {
  const field = useContext(Field);
  if (field === null) return props;
  const describedBy = [props['aria-describedby'], field.describedBy].filter(Boolean).join(' ') || undefined;
  return {
    ...props,
    id: field.id, // the label's: a field's control is always the one it labels
    'aria-describedby': describedBy,
    'aria-invalid': field.invalid ? true : props['aria-invalid'],
  };
}
