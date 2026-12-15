import { useState, type ComponentPropsWithRef } from 'react';
import { useTranslation } from 'react-i18next';

import { IconButton } from './Button';
import { cx } from './cx';
import { useFieldControl } from './FormField';
import { Eye, EyeOff } from './Icon';
import styles from './Input.module.css';

type TextInputProps = Omit<ComponentPropsWithRef<'input'>, 'type'> & {
  /** Any textual input type; "text" by default. A password takes PasswordInput. */
  type?: 'text' | 'email' | 'search' | 'tel' | 'url' | 'number';
};

/** A one-line text input; inside a FormField it is labelled, described and marked invalid by it. */
export function TextInput({ className, type = 'text', ...props }: TextInputProps) {
  const control = useFieldControl(props);
  return <input type={type} className={cx(styles['control'], className)} {...control} />;
}

type PasswordInputProps = Omit<ComponentPropsWithRef<'input'>, 'type'>;

/**
 * A password input with a button that shows the password as text and hides it again (a toggle:
 * aria-pressed, its name always "Show password").
 */
export function PasswordInput({ className, ...props }: PasswordInputProps) {
  const { t } = useTranslation('common');
  const [shown, setShown] = useState(false);
  const control = useFieldControl(props);
  return (
    <div className={cx(styles['password'], className)}>
      <input type={shown ? 'text' : 'password'} className={styles['control']} {...control} />
      <IconButton
        size="sm"
        className={styles['reveal']}
        label={t('ui.showPassword')}
        aria-pressed={shown}
        aria-controls={control.id}
        disabled={props.disabled}
        icon={shown ? <EyeOff size={16} /> : <Eye size={16} />}
        onClick={() => {
          setShown((s) => !s);
        }}
      />
    </div>
  );
}

type TextareaProps = ComponentPropsWithRef<'textarea'>;

/** A multi-line text input, resizable in height; inside a FormField, wired like TextInput. */
export function Textarea({ className, ...props }: TextareaProps) {
  const control = useFieldControl(props);
  return <textarea className={cx(styles['control'], styles['textarea'], className)} {...control} />;
}
