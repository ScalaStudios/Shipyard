import styles from "./Tabs.module.css";

export function Tabs({
  tabs,
  active,
  onChange,
}: {
  tabs: { id: string; label: string }[];
  active: string;
  onChange: (id: string) => void;
}) {
  return (
    <div className={styles.tablist} role="tablist">
      {tabs.map((tab, index) => (
        <button
          key={tab.id}
          type="button"
          role="tab"
          aria-selected={tab.id === active}
          tabIndex={tab.id === active ? 0 : -1}
          onKeyDown={(event) => {
            const last = tabs.length - 1;
            let next = index;
            if (event.key === "ArrowRight") next = index === last ? 0 : index + 1;
            else if (event.key === "ArrowLeft") next = index === 0 ? last : index - 1;
            else if (event.key === "Home") next = 0;
            else if (event.key === "End") next = last;
            else return;
            event.preventDefault();
            event.currentTarget.parentElement?.querySelectorAll("button")[next]?.focus();
            onChange(tabs[next].id);
          }}
          className={`${styles.tab} ${tab.id === active ? styles.active : ""}`}
          onClick={() => onChange(tab.id)}
        >
          {tab.label}
        </button>
      ))}
    </div>
  );
}
