import StatusMark, { type StatusMarkStatus } from "../reactbits/StatusMark";

function markStatus(status: string): StatusMarkStatus {
  switch (status) {
    case "succeeded":
    case "completed":
    case "success":
      return "done";
    case "failed":
    case "error":
    case "timed_out":
      return "failed";
    case "running":
    case "leased":
    case "leasing":
      return "running";
    case "canceled":
    case "cancelled":
    case "skipped":
    case "skipped_exists":
      return "cancelled";
    default:
      return "pending";
  }
}

export function RunStatus({ status, label, iconOnly = false, size = 16 }: {
  status: string;
  label?: string;
  iconOnly?: boolean;
  size?: number;
}) {
  const mark = markStatus(status);
  return (
    <StatusMark
      status={mark}
      label={iconOnly ? undefined : label ?? status}
      size={size}
      fontSize={13}
      strike={false}
      color={mark === "cancelled" || mark === "pending" ? "var(--sy-color-text-muted)" : "var(--sy-color-status-info)"}
      doneColor="var(--sy-color-status-success)"
      errorColor="var(--sy-color-status-danger)"
    />
  );
}
