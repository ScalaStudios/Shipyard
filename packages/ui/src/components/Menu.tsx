import { useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Icon } from "./Icon";
import styles from "./Menu.module.css";

export type MenuItem =
  | { type?: "item"; id: string; label: ReactNode; icon?: ReactNode; hint?: ReactNode; checked?: boolean; danger?: boolean; onSelect: () => void }
  | { type: "label"; id: string; label: ReactNode }
  | { type: "separator"; id: string };

type Placement = "bottom-start" | "bottom-end" | "top-start" | "right-end";

export function Menu({
  trigger,
  label,
  items,
  placement = "bottom-start",
  triggerClassName,
  triggerId,
  disabled,
  width = 240,
}: {
  trigger: ReactNode;
  label: string;
  items: MenuItem[];
  placement?: Placement;
  triggerClassName?: string;
  triggerId?: string;
  disabled?: boolean;
  width?: number | "trigger";
}) {
  const [open, setOpen] = useState(false);
  const [style, setStyle] = useState<CSSProperties & { "--menu-space"?: string }>({});
  const buttonRef = useRef<HTMLButtonElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const id = useId();

  useLayoutEffect(() => {
    if (!open) return;
    function place() {
      const r = buttonRef.current?.getBoundingClientRect();
      if (!r) return;
      const w = width === "trigger" ? r.width : width;
      const left = Math.min(Math.max(8, placement === "bottom-end" ? r.right - w : placement === "right-end" ? r.right + 8 : r.left), window.innerWidth - w - 8);
      if (placement === "top-start") setStyle({ left, bottom: window.innerHeight - r.top + 6, width: w });
      else if (placement === "right-end") setStyle({ left, bottom: window.innerHeight - r.bottom, width: w });
      else {
        const below = window.innerHeight - r.bottom - 16;
        const above = r.top - 16;
        const flip = above > below && below < (listRef.current?.scrollHeight ?? 0);
        const offset = flip ? { bottom: window.innerHeight - r.top + 8 } : { top: r.bottom + 8 };
        setStyle({ left, width: w, ...offset, "--menu-space": `${Math.max(0, flip ? above : below)}px` });
      }
    }
    place();
    window.addEventListener("resize", place);
    return () => window.removeEventListener("resize", place);
  }, [open, placement, width]);

  useEffect(() => {
    if (!open) return;
    (listRef.current?.querySelector<HTMLElement>('[aria-checked="true"]') ?? listRef.current?.querySelector<HTMLElement>('[role^="menuitem"]'))?.focus();
    function onDown(event: MouseEvent) {
      const target = event.target as Node;
      if (buttonRef.current?.contains(target) || listRef.current?.contains(target)) return;
      setOpen(false);
    }
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, [open]);

  function close() {
    setOpen(false);
    buttonRef.current?.focus();
  }

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const nodes = [...(listRef.current?.querySelectorAll<HTMLElement>('[role^="menuitem"]') ?? [])];
    const index = nodes.indexOf(document.activeElement as HTMLElement);
    if (event.key === "Escape" || event.key === "Tab") {
      event.preventDefault();
      close();
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      nodes[(index + 1) % nodes.length]?.focus();
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      nodes[(index - 1 + nodes.length) % nodes.length]?.focus();
    } else if (event.key === "Home") {
      event.preventDefault();
      nodes[0]?.focus();
    } else if (event.key === "End") {
      event.preventDefault();
      nodes[nodes.length - 1]?.focus();
    }
  }

  return (
    <>
      <button
        ref={buttonRef}
        id={triggerId}
        type="button"
        disabled={disabled}
        className={triggerClassName}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        aria-label={label}
        onClick={() => setOpen((v) => !v)}
      >
        {trigger}
      </button>
      {open
        ? createPortal(
            <div ref={listRef} id={id} role="menu" aria-label={label} className={styles.menu} style={style} onKeyDown={onKeyDown}>
              {items.map((item) => {
                if (item.type === "separator") return <div key={item.id} role="separator" className={styles.separator} />;
                if (item.type === "label") return <div key={item.id} className={styles.label}>{item.label}</div>;
                const checkable = item.checked !== undefined;
                return (
                  <button
                    key={item.id}
                    type="button"
                    role={checkable ? "menuitemradio" : "menuitem"}
                    aria-checked={checkable ? item.checked : undefined}
                    title={typeof item.label === "string" ? item.label : undefined}
                    tabIndex={-1}
                    className={styles.item}
                    data-danger={item.danger || undefined}
                    onClick={() => {
                      close();
                      item.onSelect();
                    }}
                  >
                    {item.icon ? <span className={styles.icon}>{item.icon}</span> : null}
                    <span className={styles.text}>{item.label}</span>
                    {item.hint ? <span className={styles.hint}>{item.hint}</span> : null}
                    {item.checked ? <span className={styles.check}><Icon name="check" /></span> : null}
                  </button>
                );
              })}
            </div>,
            document.body,
          )
        : null}
    </>
  );
}
