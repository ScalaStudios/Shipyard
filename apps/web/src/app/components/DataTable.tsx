import { Children, cloneElement, useState, type ReactElement, type ReactNode } from "react";
import { Button, Icon } from "@shipyard/ui";
import styles from "./DataTable.module.css";

export function usePagination<T>(items: T[], pageSize = 10) {
  const [page, setPage] = useState(0);
  const last = Math.max(0, Math.ceil(items.length / pageSize) - 1);
  const current = Math.min(page, last);
  const start = current * pageSize;

  return {
    visible: items.slice(start, start + pageSize),
    reset: () => setPage(0),
    controls: last > 0 ? (
      <div className={styles.pagination}>
        <span aria-live="polite" aria-atomic="true">
          {start + 1}–{Math.min(start + pageSize, items.length)} of {items.length}
        </span>
        <Button type="button" size="compact" aria-label="Previous page" disabled={current === 0} onClick={() => setPage(current - 1)}>
          <Icon name="chevronLeft" />
        </Button>
        <Button type="button" size="compact" aria-label="Next page" disabled={current === last} onClick={() => setPage(current + 1)}>
          <Icon name="chevronRight" />
        </Button>
      </div>
    ) : null,
  };
}

export function DataTable({ children: [head, body], pageSize, stacked }: {
  children: [ReactElement, ReactElement<{ children: ReactNode }>];
  pageSize?: number;
  stacked?: boolean;
}) {
  const { visible, controls } = usePagination(Children.toArray(body.props.children), pageSize);
  return (
    <>
      <div className={styles.wrap}>
        <table className={styles.table} data-stacked={stacked || undefined}>
          {head}
          {cloneElement(body, {}, visible)}
        </table>
      </div>
      {controls}
    </>
  );
}
