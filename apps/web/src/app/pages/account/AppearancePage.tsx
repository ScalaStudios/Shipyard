import { PageHeader } from "../../components/PageHeader";
import { useTheme, type Theme } from "../../theme";
import { Section, sectionStyles } from "../settings/Section";

const MODES: { id: Theme; label: string }[] = [
  { id: "system", label: "System" },
  { id: "dark", label: "Dark" },
  { id: "light", label: "Light" },
];

export function AppearancePage() {
  const { theme, setTheme } = useTheme();

  return (
    <div>
      <PageHeader title="Appearance" description="Stored in this browser. Press Ctrl K and type “theme” to switch from anywhere." />
      <Section title="Theme">
        <div className={sectionStyles.choices} role="radiogroup" aria-label="Theme">
          {MODES.map((mode) => (
            <button
              key={mode.id}
              type="button"
              role="radio"
              aria-checked={theme === mode.id}
              className={sectionStyles.choice}
              onClick={() => setTheme(mode.id)}
            >
              <span className={sectionStyles.swatch} data-mode={mode.id} aria-hidden="true">
                <span />
                <span />
              </span>
              {mode.label}
            </button>
          ))}
        </div>
      </Section>
    </div>
  );
}
