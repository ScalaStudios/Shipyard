import { useId, type ReactNode } from "react";
import { motion, useReducedMotion } from "motion/react";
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
  const name = useId();
  const reducedMotion = useReducedMotion();
  return (
    <div className={styles.segmented} role="radiogroup" aria-label={label} aria-labelledby={labelledBy}>
      {options.map((o) => (
        <label key={String(o.value)}>
          <input type="radio" name={name} checked={value === o.value} onChange={() => onChange(o.value)} />
          {value === o.value ? (
            <motion.span
              className={styles.selection}
              layoutId={reducedMotion ? undefined : name}
              transition={{ type: "spring", stiffness: 550, damping: 38 }}
            />
          ) : null}
          {o.label}
        </label>
      ))}
    </div>
  );
}
