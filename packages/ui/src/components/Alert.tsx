import type { ReactNode } from "react";
import { Icon, type IconName } from "./Icon";
import styles from "./Alert.module.css";

const icons = { danger: "failure", warning: "warning", info: "info" } satisfies Record<string, IconName>;

export function Alert({ tone = "danger", icon, children }: { tone?: keyof typeof icons; icon?: IconName; children: ReactNode }) {
  return (
    <p className={styles.alert} data-tone={tone} role={tone === "danger" ? "alert" : undefined}>
      <Icon name={icon ?? icons[tone]} />
      <span>{children}</span>
    </p>
  );
}
