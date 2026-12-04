import type { ReactNode } from "react";
import { Icon, type IconName } from "./Icon";
import styles from "./StatusBadge.module.css";

export type Status = "success" | "warning" | "danger" | "info" | "neutral";

const labels: Record<Status, string> = {
  success: "Success",
  warning: "Warning",
  danger: "Failed",
  info: "Info",
  neutral: "Unknown",
};

const icons: Record<Status, IconName> = {
  success: "success",
  warning: "warning",
  danger: "failure",
  info: "clock",
  neutral: "minus",
};

export function StatusBadge({ status, children }: { status: Status; children?: ReactNode }) {
  return (
    <span className={`${styles.badge} ${styles[status]}`} data-status={status}>
      <Icon name={icons[status]} size={14} />
      <span>{children ?? labels[status]}</span>
    </span>
  );
}

export function StatusIcon({ status, size = 16 }: { status: Status; size?: number }) {
  return (
    <span className={styles.icon} data-status={status}>
      <Icon name={icons[status]} size={size} />
    </span>
  );
}
