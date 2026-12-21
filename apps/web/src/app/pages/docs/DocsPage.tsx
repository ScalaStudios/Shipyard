import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { EmptyState } from "@shipyard/ui";
import { api, type OpenAPISchema } from "../../api";
import { CodeBlock } from "../../components/CodeBlock";
import { PageHeader } from "../../components/PageHeader";
import { TableSkeleton } from "../../components/TableSkeleton";
import { Tabs } from "../../components/Tabs";
import { usePageTitle } from "../../lib/usePageTitle";
import table from "../../components/DataTable.module.css";
import styles from "./DocsPage.module.css";

type Schema = OpenAPISchema;
type Parameter = { $ref?: string; name: string; in: string; required?: boolean; description?: string; schema?: Schema };
type Operation = {
  method: string;
  path: string;
  tag: string;
  summary?: string;
  description?: string;
  permission?: string;
  public: boolean;
  parameters: Parameter[];
  body?: Schema;
  responses: { code: string; description: string; schema?: Schema }[];
};
type Spec = {
  tags?: { name: string }[];
  paths: Record<string, Record<string, unknown>>;
  components: { schemas: Record<string, Schema>; parameters: Record<string, Parameter>; responses: Record<string, { description: string; content?: Record<string, { schema: Schema }> }> };
};

const METHODS = ["get", "post", "put", "patch", "delete"];
const LANGS = [
  { id: "curl", label: "cURL" },
  { id: "js", label: "JavaScript" },
  { id: "python", label: "Python" },
  { id: "cli", label: "CLI" },
];
const CLI: Record<string, string> = {
  "GET /api/v1/me": "shipyard whoami",
  "GET /api/v1/system/info": "shipyard status",
  "POST /api/v1/orgs/{orgID}/projects/{projectID}/pipelines/{pipelineID}/runs": "shipyard run --org $orgID --project $projectID --pipeline $pipelineID",
};

function refName(ref: string) {
  return ref.slice(ref.lastIndexOf("/") + 1);
}

function operations(spec: Spec): Operation[] {
  const out: Operation[] = [];
  for (const [path, item] of Object.entries(spec.paths)) {
    const shared = (item.parameters as Parameter[] | undefined) ?? [];
    for (const method of METHODS) {
      const op = item[method] as Record<string, any> | undefined;
      if (!op) continue;
      const parameters = [...shared, ...(op.parameters ?? [])].map((p: Parameter) => (p.$ref ? spec.components.parameters[refName(p.$ref)] : p));
      const responses = Object.entries((op.responses ?? {}) as Record<string, any>).map(([code, r]) => {
        const res = r.$ref ? spec.components.responses[refName(r.$ref)] : r;
        return { code, description: res.description, schema: res.content?.["application/json"]?.schema };
      });
      out.push({
        method: method.toUpperCase(),
        path,
        tag: op.tags?.[0] ?? "other",
        summary: op.summary,
        description: op.description,
        permission: op["x-required-permission"],
        public: Array.isArray(op.security) && op.security.length === 0,
        parameters,
        body: op.requestBody?.content?.["application/json"]?.schema,
        responses,
      });
    }
  }
  const order = (spec.tags ?? []).map((t) => t.name);
  const rank = (tag: string) => (order.includes(tag) ? order.indexOf(tag) : order.length);
  return out.sort((a, b) => rank(a.tag) - rank(b.tag) || a.path.localeCompare(b.path) || METHODS.indexOf(a.method.toLowerCase()) - METHODS.indexOf(b.method.toLowerCase()));
}

function sample(spec: Spec, schema: Schema | undefined, depth = 0): unknown {
  if (!schema || depth > 3) return null;
  if (schema.$ref) return sample(spec, spec.components.schemas[refName(schema.$ref)], depth + 1);
  if (schema.example !== undefined) return schema.example;
  if (schema.enum) return schema.enum[0];
  const type = Array.isArray(schema.type) ? schema.type[0] : schema.type;
  if (type === "object" || schema.properties) {
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(schema.properties ?? {})) out[k] = sample(spec, v, depth + 1);
    return out;
  }
  if (type === "array") return [];
  if (type === "integer" || type === "number") return 0;
  if (type === "boolean") return false;
  return "";
}

function example(spec: Spec, op: Operation, lang: string) {
  const body = op.body ? JSON.stringify(sample(spec, op.body), null, 2) : "";
  const query = op.parameters.filter((p) => p.in === "query");
  const auth = !op.public;
  if (lang === "cli") return CLI[`${op.method} ${op.path}`] ?? "";
  if (lang === "curl") {
    const url = `"$SHIPYARD_URL${op.path.replace(/\{(\w+)\}/g, "$$$1")}"`;
    return [
      `curl${op.method === "GET" ? "" : ` -X ${op.method}`} ${url}`,
      auth ? `  -H "Authorization: Bearer $SHIPYARD_TOKEN"` : "",
      body ? `  -H "Content-Type: application/json"` : "",
      body ? `  -d '${body.replace(/\n\s*/g, " ")}'` : "",
    ]
      .filter(Boolean)
      .join(" \\\n");
  }
  if (lang === "js") {
    const opts = [`method: "${op.method}"`, auth ? `headers: { Authorization: \`Bearer \${process.env.SHIPYARD_TOKEN}\`${body ? `, "Content-Type": "application/json"` : ""} }` : "", body ? `body: JSON.stringify(${body.replace(/\n/g, "\n  ")})` : ""].filter(Boolean);
    return `const res = await fetch(\`\${process.env.SHIPYARD_URL}${op.path.replace(/\{/g, "${")}\`, {\n  ${opts.join(",\n  ")},\n});\nconst data = await res.json();`;
  }
  const args = [auth ? `headers={"Authorization": f"Bearer {os.environ['SHIPYARD_TOKEN']}"}` : "", body ? `json=${body.replace(/true/g, "True").replace(/false/g, "False").replace(/null/g, "None").replace(/\n/g, "\n    ")}` : "", query.length ? `params={${query.map((p) => `"${p.name}": ...`).join(", ")}}` : ""].filter(Boolean);
  return `import os, requests\n\nres = requests.${op.method.toLowerCase()}(\n    f"{os.environ['SHIPYARD_URL']}${op.path}",\n    ${args.join(",\n    ")}${args.length ? "," : ""}\n)\nres.raise_for_status()\ndata = res.json()`;
}

function typeLabel(schema?: Schema): string {
  if (!schema) return "";
  if (schema.$ref) return refName(schema.$ref);
  const type = Array.isArray(schema.type) ? schema.type.filter((t) => t !== "null").join(" | ") : schema.type ?? "object";
  if (type === "array") return `${typeLabel(schema.items)}[]`;
  return type;
}

function SchemaLink({ schema }: { schema?: Schema }) {
  if (!schema) return null;
  const target = schema.$ref ?? schema.items?.$ref;
  if (target) return <a href={`#schema-${refName(target)}`} className="mono">{typeLabel(schema)}</a>;
  if (schema.properties) {
    return (
      <span className="mono">
        {"{ "}
        {Object.entries(schema.properties).map(([k, v], i) => (
          <span key={k}>
            {i ? ", " : ""}
            {k}: <SchemaLink schema={v} />
          </span>
        ))}
        {" }"}
      </span>
    );
  }
  return <span className="mono">{typeLabel(schema)}</span>;
}

function Properties({ spec, schema }: { spec: Spec; schema: Schema }) {
  const resolved = schema.$ref ? spec.components.schemas[refName(schema.$ref)] : schema;
  const required = new Set(resolved.required ?? []);
  return (
    <table className={styles.props}>
      <tbody>
        {Object.entries(resolved.properties ?? {})
          .sort(([a], [b]) => Number(required.has(b)) - Number(required.has(a)))
          .map(([name, prop]) => (
          <tr key={name}>
            <td className="mono">
              {name}
              {required.has(name) ? <span className={styles.required}> required</span> : null}
            </td>
            <td>
              <SchemaLink schema={prop} />
              {prop.enum ? <span className={styles.enum}> {prop.enum.join(" · ")}</span> : null}
            </td>
            <td className={styles.desc}>{prop.description}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function inlineCode(text: string) {
  return text.split("`").map((part, i) => (i % 2 ? <code key={i}>{part}</code> : part));
}

function anchor(op: Operation) {
  return `op-${op.method.toLowerCase()}-${op.path.replace(/[^a-z0-9]+/gi, "-")}`;
}

function readLang() {
  try {
    return localStorage.getItem("shipyard.docs.lang") ?? "curl";
  } catch {
    return "curl";
  }
}

function OperationView({ spec, op, picked, onPick }: { spec: Spec; op: Operation; picked: string; onPick: (lang: string) => void }) {
  const langs = LANGS.filter((l) => l.id !== "cli" || CLI[`${op.method} ${op.path}`]);
  const lang = langs.some((l) => l.id === picked) ? picked : "curl";
  return (
    <section id={anchor(op)} className={styles.op}>
      <h3 className={styles.opTitle}>{op.summary}</h3>
      <div className={styles.endpoint}>
        <span className={styles.method} data-method={op.method}>
          {op.method}
        </span>
        <code>{op.path}</code>
      </div>
      {op.description ? <p className={styles.opDesc}>{inlineCode(op.description)}</p> : null}
      <dl className={styles.meta}>
        <dt>Token permission</dt>
        <dd>
          {op.public ? (
            "None, public"
          ) : op.permission ? (
            <code>{op.permission}</code>
          ) : (
            <span className={styles.desc}>Browser session only. Fine-grained tokens are refused.</span>
          )}
        </dd>
      </dl>
      <div className={styles.columns}>
        <div className={styles.detail}>
          {op.parameters.length ? (
            <>
              <h4>Parameters</h4>
              <table className={styles.props}>
                <tbody>
                  {op.parameters.map((p) => (
                    <tr key={`${p.in}-${p.name}`}>
                      <td className="mono">
                        {p.name}
                        {p.required ? <span className={styles.required}> required</span> : null}
                      </td>
                      <td>
                        <span className={styles.enum}>{p.in}</span> <SchemaLink schema={p.schema} />
                      </td>
                      <td className={styles.desc}>{p.description}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </>
          ) : null}
          {op.body ? (
            <>
              <h4>Request body</h4>
              <Properties spec={spec} schema={op.body} />
            </>
          ) : null}
          <h4>Responses</h4>
          <table className={styles.props}>
            <tbody>
              {op.responses.map((r) => (
                <tr key={r.code}>
                  <td className="mono">{r.code}</td>
                  <td>{r.description}</td>
                  <td>
                    <SchemaLink schema={r.schema} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div className={styles.examples}>
          <Tabs tabs={langs} active={lang} onChange={onPick} />
          <CodeBlock code={example(spec, op, lang)} language={lang === "js" ? "javascript" : lang === "python" ? "python" : "bash"} />
        </div>
      </div>
    </section>
  );
}

export function DocsPage() {
  usePageTitle("API reference");
  const query = useQuery({ queryKey: ["openapi"], queryFn: () => api.openapi() as Promise<Spec>, staleTime: Infinity });
  const [filter, setFilter] = useState("");
  const [lang, setLang] = useState(readLang);

  function pickLang(next: string) {
    setLang(next);
    try {
      localStorage.setItem("shipyard.docs.lang", next);
    } catch {
      return;
    }
  }
  const spec = query.data;
  useEffect(() => {
    if (!spec || !location.hash) return;
    const target = document.getElementById(location.hash.slice(1));
    const group = target?.closest("details");
    if (group) {
      group.open = true;
      target?.scrollIntoView();
    }
  }, [spec]);

  const ops = useMemo(() => (spec ? operations(spec) : []), [spec]);
  const needle = filter.trim().toLowerCase();
  const visible = ops.filter((op) => !needle || `${op.method} ${op.path} ${op.summary} ${op.permission ?? ""}`.toLowerCase().includes(needle));
  const tags = [...new Set(visible.map((op) => op.tag))];

  return (
    <div>
      <PageHeader
        title="API reference"
        description={
          <>
            Generated from the OpenAPI document the server enforces. Download it as <a href="/api/v1/openapi.yaml">YAML</a> or{" "}
            <a href="/api/v1/openapi.json">JSON</a>.
          </>
        }
      />
      {query.isPending ? (
        <TableSkeleton />
      ) : !spec ? (
        <EmptyState title="The API description could not be loaded" description="Reload the page, or open /api/v1/openapi.json directly." />
      ) : (
        <div className={styles.layout}>
          <nav className={styles.index} aria-label="Endpoints">
            <input className={table.input} type="search" placeholder="Filter endpoints" aria-label="Filter endpoints" value={filter} onChange={(e) => setFilter(e.target.value)} />
            {tags.map((tag) => (
              <div key={tag} className={styles.indexGroup}>
                <span>{tag}</span>
                {visible
                  .filter((op) => op.tag === tag)
                  .map((op) => (
                    <a key={anchor(op)} href={`#${anchor(op)}`}>
                      <span className={styles.method} data-method={op.method}>
                        {op.method}
                      </span>
                      {op.summary}
                    </a>
                  ))}
              </div>
            ))}
          </nav>
          <div className={styles.content}>
            {!visible.length ? <EmptyState title="No matching endpoints" /> : null}
            {!needle ? (
              <section className={styles.intro}>
                <h2>Authentication</h2>
                <p>
                  Send a personal access token as <code>Authorization: Bearer sy_pat_…</code>. Create one under{" "}
                  <Link to="/account/tokens/new">Access tokens</Link> with only the permissions listed on the endpoints you call. Examples read
                  the base URL from <code>SHIPYARD_URL</code> and the token from <code>SHIPYARD_TOKEN</code>.
                </p>
                <p>
                  A request outside the token's organizations or projects returns <code>404</code>, a missing permission returns{" "}
                  <code>403</code>, and repeated invalid tokens from one address return <code>429</code>.
                </p>
              </section>
            ) : null}
            {tags.map((tag) => (
              <details key={tag} open={Boolean(needle)}>
                <summary className={styles.tag}>{tag}</summary>
                {visible
                  .filter((op) => op.tag === tag)
                  .map((op) => (
                    <OperationView key={anchor(op)} spec={spec} op={op} picked={lang} onPick={pickLang} />
                  ))}
              </details>
            ))}
            {visible.length ? (
              <details>
                <summary className={styles.tag}>Schemas</summary>
                {Object.entries(spec.components.schemas).map(([name, schema]) => (
                  <section key={name} id={`schema-${name}`} className={styles.op}>
                    <h3 className={`${styles.opTitle} mono`}>{name}</h3>
                    {schema.properties ? <Properties spec={spec} schema={schema} /> : <span className={styles.desc}>{typeLabel(schema)}</span>}
                  </section>
                ))}
              </details>
            ) : null}
          </div>
        </div>
      )}
    </div>
  );
}
