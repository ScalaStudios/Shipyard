import { useState } from "react";
import { Button, Icon } from "@shipyard/ui";
import styles from "./SecretReveal.module.css";

export function SecretReveal({ token, onDone, doneLabel = "Done" }: { token: string; onDone: () => void; doneLabel?: string }) {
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
          <h2>Copy your token now</h2>
          <p>This is the only time Shipyard shows it. Only a hash is stored, so a lost token cannot be recovered, only rotated.</p>
        </div>
      </div>
      <div className={styles.value}>
        <code aria-label="Token value">{token}</code>
        <Button type="button" variant={copied ? "secondary" : "primary"} icon={<Icon name={copied ? "success" : "copy"} />} onClick={() => void copy()}>
          {copied ? "Copied" : "Copy"}
        </Button>
      </div>
      {failed ? <p className={styles.fail}>Clipboard access was blocked. Select the token and copy it manually.</p> : null}
      <p className={styles.usage}>
        Send it as <code>Authorization: Bearer &lt;token&gt;</code>.
      </p>
      <div>
        <Button type="button" variant="secondary" onClick={onDone}>
          {doneLabel}
        </Button>
      </div>
    </div>
  );
}
