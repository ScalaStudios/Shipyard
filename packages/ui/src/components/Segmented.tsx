import type { ReactNode } from "react";
import styles from "./Segmented.module.css";

export function Segmented<T extends string | number>({
  value,
  options,
  onChange,
  label,
  labelledBy,
}: {
  value: T;
  options: { value: T; label: ReactNode }[];
  onChange: (value: T) => void;
  label?: string;
  labelledBy?: string;
}) {
  return (
    <div className={styles.segmented} role="radiogroup" aria-label={label} aria-labelledby={labelledBy}>
      {options.map((o) => (
        <button key={String(o.value)} type="button" role="radio" aria-checked={value === o.value} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  );
}
