import type { ReactNode } from "react";
import { Icon, type IconName } from "./Icon";
import styles from "./Tag.module.css";

export function Tag({ children, icon, tone = "neutral", title }: { children: ReactNode; icon?: IconName; tone?: "neutral" | "warning" | "danger"; title?: string }) {
  return (
    <span className={styles.tag} data-tone={tone} title={title}>
      {icon ? <Icon name={icon} size={12} /> : null}
      {children}
    </span>
  );
}
