import { useState, type ReactNode } from "react";
import { Button, Icon } from "@shipyard/ui";
import styles from "./SecretReveal.module.css";

export function SecretReveal({
  token,
  onDone,
  doneLabel = "Done",
  title = "Copy your token now",
  description = "This is the only time Shipyard shows it. Only a hash is stored, so a lost token cannot be recovered, only rotated.",
  label = "Token value",
  usage = (
    <>
      Send it as <code>Authorization: Bearer &lt;token&gt;</code>.
    </>
  ),
}: {
  token: string;
  onDone: () => void;
  doneLabel?: string;
  title?: string;
  description?: string;
  label?: string;
  usage?: ReactNode;
}) {
  const [copied, setCopied] = useState(false);
  const [failed, setFailed] = useState(false);

  async function copy() {
    try {
      await navigator.clipboard.writeText(token);
      setCopied(true);
      setFailed(false);
    } catch {
      setFailed(true);
    }
  }

  return (
    <div className={styles.reveal} role="status">
      <div className={styles.head}>
        <Icon name="success" size={20} variant="Bold" className={styles.ok} />
        <div>
          <h2>{title}</h2>
          <p>{description}</p>
        </div>
      </div>
      <div className={styles.value}>
        <code aria-label={label}>{token}</code>
        <Button type="button" variant={copied ? "secondary" : "primary"} icon={<Icon name={copied ? "success" : "copy"} />} onClick={() => void copy()}>
          {copied ? "Copied" : "Copy"}
        </Button>
      </div>
      {failed ? <p className={styles.fail}>Clipboard access was blocked. Select the value and copy it manually.</p> : null}
      {usage ? <div className={styles.usage}>{usage}</div> : null}
      <div>
        <Button type="button" variant="secondary" onClick={onDone}>
          {doneLabel}
        </Button>
      </div>
    </div>
  );
}
