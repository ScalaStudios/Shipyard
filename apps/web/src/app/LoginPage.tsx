import { FormEvent, useEffect, useState } from "react";
import { Button, Icon } from "@shipyard/ui";
import { Harbor } from "./components/Harbor";
import styles from "./LoginPage.module.css";
import { api, OIDCProvider } from "./api";
import { usePageTitle } from "./lib/usePageTitle";

export function LoginPage({
  allowRegister,
  firstRun,
  onAuthed,
}: {
  allowRegister: boolean;
  firstRun: boolean;
  onAuthed: () => void;
}) {
  const [mode, setMode] = useState<"login" | "register">(firstRun ? "register" : "login");
  usePageTitle(mode === "login" ? "Sign in" : "Create an account");
  const [login, setLogin] = useState("");
  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [capsLock, setCapsLock] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [providers, setProviders] = useState<OIDCProvider[]>([]);

  useEffect(() => {
    void api
      .oidcProviders()
      .then((res) => setProviders(res.providers ?? []))
      .catch(() => setProviders([]));
  }, []);

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setLoading(true);
    setError("");
    try {
      if (mode === "register") {
        await api.register({ username, email, password });
      } else {
        await api.login({ login, password });
      }
      onAuthed();
    } catch (err) {
      setError(err instanceof Error ? err.message : "authentication failed");
    } finally {
      setLoading(false);
    }
  }

  function providerLabel(p: OIDCProvider) {
    switch (p.kind) {
      case "github":
        return "Continue with GitHub";
      case "gitlab":
        return "Continue with GitLab";
      case "forgejo":
        return "Continue with Forgejo";
      case "gitea":
        return "Continue with Gitea";
      case "entra":
        return "Continue with Microsoft";
      case "discord":
        return "Continue with Discord";
      case "halo":
        return "Continue with Halo";
      default:
        return `Continue with ${p.name}`;
    }
  }

  return (
    <main className={styles.page}>
      <svg className={styles.fold} viewBox="0 0 640 320" aria-hidden="true" preserveAspectRatio="none">
        <defs>
          <linearGradient id="ember" x2="1" y2=".4">
            <stop stopColor="#a93018" />
            <stop offset="1" stopColor="#ec561b" />
          </linearGradient>
        </defs>
        <path fill="#ffca79" d="M0 320C112 90 473 211 640 0H0Z" />
        <path fill="#ffa043" d="M0 267C136 68 435 188 563 0H0Z" />
        <path fill="#fc7628" d="M0 211C141 52 381 164 482 0H0Z" />
        <path fill="url(#ember)" d="M0 158C152 33 313 138 394 0H0Z" />
      </svg>
      <div className={styles.atmosphere}>
        <Harbor />
      </div>
      <form className={styles.panel} onSubmit={onSubmit}>
        <div className={styles.brand}>
          <img src="/shipyard-mark.svg" width={48} height={48} alt="" />
          <span>Shipyard</span>
        </div>
        <div key={mode} className={styles.panelHead}>
          <h1>{mode === "login" ? "Sign in" : firstRun ? "Create the first account" : "Create an account"}</h1>
          {mode === "register" && firstRun ? (
            <p className={styles.copy}>This account becomes the administrator of this Shipyard instance.</p>
          ) : null}
        </div>

        {mode === "register" ? (
          <>
            <label className={styles.field}>
              <span>Username</span>
              <input name="username" spellCheck={false} value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" required />
            </label>
            <label className={styles.field}>
              <span>Email</span>
              <input name="email" spellCheck={false} type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="email" required />
            </label>
          </>
        ) : (
          <label className={styles.field}>
            <span>Username or email</span>
            <input name="login" spellCheck={false} value={login} onChange={(e) => setLogin(e.target.value)} autoComplete="username" required />
          </label>
        )}

        <div className={styles.field}>
          <label htmlFor="password">Password</label>
          <div className={styles.password}>
            <input
              id="password"
              name="password"
              type={showPassword ? "text" : "password"}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              onKeyUp={(e) => setCapsLock(e.getModifierState("CapsLock"))}
              onBlur={() => setCapsLock(false)}
              autoComplete={mode === "login" ? "current-password" : "new-password"}
              required
              minLength={8}
            />
            <button type="button" aria-label={showPassword ? "Hide password" : "Show password"} onClick={() => setShowPassword(!showPassword)}>
              <Icon name={showPassword ? "eyeOff" : "eye"} size={18} />
            </button>
          </div>
          {capsLock ? <span aria-live="polite">Caps Lock is on</span> : null}
        </div>

        {error ? (
          <div className={styles.error} role="alert">
            {error}
          </div>
        ) : null}

        <Button type="submit" variant="primary" loading={loading}>
          {mode === "login" ? "Sign in" : "Create account"}
        </Button>

        {providers.length > 0 ? (
          <div className={styles.oauth}>
            <div className={styles.oauthDivider}>or</div>
            {providers.map((p) => (
              <a key={p.name} className={styles.oauthLink} href={`/api/v1/auth/oidc/${p.name}/start`}>
                {p.kind === "halo" ? <img width={20} height={20} className={styles.oauthIcon} src="/halo-mark.svg" alt="" /> : null}
                {providerLabel(p)}
              </a>
            ))}
          </div>
        ) : null}

        {allowRegister ? (
          <button
            type="button"
            className={styles.switch}
            disabled={loading}
            onClick={() => {
              setMode(mode === "login" ? "register" : "login");
              setError("");
              setPassword("");
              setShowPassword(false);
              setCapsLock(false);
            }}
          >
            {mode === "login" ? "Need an account? Register" : "Already registered? Sign in"}
          </button>
        ) : null}
      </form>
    </main>
  );
}
