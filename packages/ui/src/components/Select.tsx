import type { ReactNode } from "react";
import { Icon } from "./Icon";
import { Menu } from "./Menu";
import styles from "./Select.module.css";

export type SelectOption<T extends string> = { value: T; label: ReactNode };

export function Select<T extends string>({
  value,
  options,
  onChange,
  label,
  id,
  disabled,
  placeholder = "Select…",
  className,
}: {
  value: T;
  options: SelectOption<T>[];
  onChange: (value: T) => void;
  label: string;
  id?: string;
  disabled?: boolean;
  placeholder?: string;
  className?: string;
}) {
  const current = options.find((o) => o.value === value);
  return (
    <Menu
      label={label}
      triggerId={id}
      disabled={disabled}
      width="trigger"
      triggerClassName={className ? `${styles.trigger} ${className}` : styles.trigger}
      trigger={
        <>
          <span className={current ? styles.value : styles.placeholder}>{current ? current.label : placeholder}</span>
          <Icon name="chevronDown" size={14} />
        </>
      }
      items={options.map((o) => ({ id: o.value, label: o.label, checked: o.value === value, onSelect: () => onChange(o.value) }))}
    />
  );
}
