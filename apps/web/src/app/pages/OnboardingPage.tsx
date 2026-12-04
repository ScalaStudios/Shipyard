import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Button, Panel, Tag } from "@shipyard/ui";
import table from "../components/DataTable.module.css";
import { PageHeader } from "../components/PageHeader";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, OnboardingStatus } from "../api";
import { usePageTitle } from "../lib/usePageTitle";
import styles from "./OnboardingPage.module.css";

export function OnboardingPage() {
  usePageTitle("Get started");
  const { setError } = useWorkspace();
  const [status, setStatus] = useState<OnboardingStatus | null>(null);

  useEffect(() => {
    void api
      .onboarding()
      .then(setStatus)
      .catch((err) => setError(err instanceof Error ? err.message : "failed to load onboarding"));
  }, []);

  const steps = status?.steps ?? [];
  const pending = steps.filter((s) => !s.done);
  const completed = steps.filter((s) => s.done);

  function renderSteps(list: typeof steps) {
    return (
      <ol className={styles.steps}>
        {list.map((step) => (
          <li key={step.id} className={step.done ? styles.stepDone : styles.step}>
            <span className={step.done ? styles.markDone : styles.mark} aria-hidden="true">
              {step.done ? "✓" : ""}
            </span>
            <div className={styles.body}>
              <div className={styles.title}>
                {step.title}
                {step.optional ? <Tag>Optional</Tag> : null}
              </div>
              <p className={styles.detail}>{step.detail}</p>
            </div>
            <div className={styles.action}>
              {step.done ? (
                <Tag icon="check">Done</Tag>
              ) : (
                <Link to={step.href}>
                  <Button type="button" variant="secondary">
                    {step.action}
                  </Button>
                </Link>
              )}
            </div>
          </li>
        ))}
      </ol>
    );
  }

  return (
    <div className={table.stack}>
      <PageHeader
        title="Get started"
        description="Everything needed to take this instance from empty to shipping. Steps update as you complete them."
      />
      <Panel title={status?.complete ? "Setup complete" : "Setup checklist"} count={`${completed.length} of ${steps.length} done`}>
        {pending.length ? renderSteps(pending) : null}
        {completed.length ? (
          <details className={styles.completed}>
            <summary>{completed.length} completed</summary>
            {renderSteps(completed)}
          </details>
        ) : null}
      </Panel>
    </div>
  );
}
