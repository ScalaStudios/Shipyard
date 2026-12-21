import type { ReactNode } from "react";
import { Button, Icon } from "@shipyard/ui";
import styles from "./FormField.module.css";

export function FormField({
  label,
  hint,
  htmlFor,
  children,
}: {
  label: string;
  hint?: ReactNode;
  htmlFor?: string;
  children: ReactNode;
}) {
  return (
    <div className={styles.field}>
      <label className={styles.label} htmlFor={htmlFor}>
        {label}
      </label>
      {children}
      {hint ? <p className={styles.hint}>{hint}</p> : null}
    </div>
  );
}

export function FormToggle({ label, open, onToggle, disabled }: {
  label: string;
  open: boolean;
  onToggle: (open: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <Button
      type="button"
      variant={open ? "secondary" : "primary"}
      icon={open ? undefined : <Icon name="add" />}
      aria-expanded={open}
      disabled={disabled}
      onClick={() => onToggle(!open)}
    >
      {open ? "Cancel" : label}
    </Button>
  );
}

export const formStyles = styles;
