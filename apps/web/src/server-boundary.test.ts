import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";

import ts from "typescript";
import { describe, expect, it } from "vitest";

/**
 * ADR-0031: the Next.js server presents and holds nothing.
 *
 * Go is the only backend. The Next server renders pages and serves their
 * assets; every read and every write goes from the browser to Go on the same
 * origin. That is true today, and these rules keep it true, because each of
 * the things they forbid is one small, reasonable-looking file away:
 *
 * - a Route Handler (`route.ts`) is a second API, with its own auth and its
 *   own idea of a session;
 * - a Server Action (`"use server"`) is an RPC endpoint Next mints without a
 *   contract, which Go's Origin and CSRF checks never see;
 * - a Proxy (`proxy.ts`, formerly `middleware.ts`) runs on every request and
 *   is where auth decisions start leaking out of Go;
 * - a server-only environment variable is a credential the web container
 *   would then hold;
 * - a database or AWS client is the domain logic and data access the brief
 *   forbids outright.
 *
 * The runtime half of the rule is the network: in production the web
 * container is on the edge network only and cannot reach the API, the
 * database or anything else (tools/singlehost holds that).
 */

const webRoot = join(__dirname, "..");
const srcRoot = __dirname;

function sourceFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sourceFiles(path);
    return /\.(ts|tsx|js|jsx|mjs)$/.test(name) &&
      !/\.test\.(ts|tsx)$/.test(name)
      ? [path]
      : [];
  });
}

const files = sourceFiles(srcRoot);
const parsed = files.map((path) => ({
  path: relative(webRoot, path),
  source: ts.createSourceFile(
    path,
    readFileSync(path, "utf8"),
    ts.ScriptTarget.Latest,
    true,
    path.endsWith("x") ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
  ),
}));

/** Every directive prologue entry ("use client", "use server") in a file. */
function directives(source: ts.SourceFile): string[] {
  const found: string[] = [];
  const visit = (node: ts.Node) => {
    if (
      ts.isExpressionStatement(node) &&
      ts.isStringLiteral(node.expression) &&
      (ts.isSourceFile(node.parent) || ts.isBlock(node.parent))
    ) {
      found.push(node.expression.text);
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  return found;
}

/** Every `process.env.NAME` the file reads. */
function environmentReads(source: ts.SourceFile): string[] {
  const found: string[] = [];
  const visit = (node: ts.Node) => {
    if (
      ts.isPropertyAccessExpression(node) &&
      ts.isPropertyAccessExpression(node.expression) &&
      node.expression.getText() === "process.env"
    ) {
      found.push(node.name.text);
    }
    if (
      ts.isElementAccessExpression(node) &&
      node.expression.getText() === "process.env"
    ) {
      found.push(node.argumentExpression.getText());
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  return found;
}

/**
 * Clients for things only Go may touch. Not exhaustive, and not meant to be:
 * it names the ones a hurried change would reach for.
 */
const backendOnly = [
  /^pg$/,
  /^postgres$/,
  /^@neondatabase\//,
  /^mysql2?$/,
  /^@?prisma(\/|$)/,
  /^@prisma\//,
  /^drizzle-orm$/,
  /^kysely$/,
  /^@temporalio\//,
  /^@aws-sdk\//,
  /^ioredis$/,
  /^redis$/,
  /^livekit-server-sdk$/,
  /^@anthropic-ai\//,
];

describe("ADR-0031: the Next server holds nothing", () => {
  it("finds the source it checks", () => {
    expect(parsed.length).toBeGreaterThan(50);
  });

  it("has no Route Handlers", () => {
    const handlers = files
      .filter((path) => /[\\/]route\.(ts|tsx|js|jsx|mjs)$/.test(path))
      .map((path) => relative(webRoot, path));
    expect(handlers).toEqual([]);
  });

  it("has no Proxy or middleware", () => {
    const present = ["proxy", "middleware"]
      .flatMap((name) =>
        ["ts", "js", "mjs"].flatMap((ext) => [
          join(webRoot, `${name}.${ext}`),
          join(srcRoot, `${name}.${ext}`),
        ]),
      )
      .filter((path) => existsSync(path))
      .map((path) => relative(webRoot, path));
    expect(present).toEqual([]);
  });

  it("has no Server Actions", () => {
    const actions = parsed
      .filter(({ source }) => directives(source).includes("use server"))
      .map(({ path }) => path);
    expect(actions).toEqual([]);
  });

  it("reads only public, build-time environment variables", () => {
    const serverOnly = parsed.flatMap(({ path, source }) =>
      environmentReads(source)
        .filter((name) => !name.startsWith("NEXT_PUBLIC_"))
        .map((name) => `${path}: ${name}`),
    );
    expect(serverOnly).toEqual([]);
  });

  it("depends on no client for the database, workflows, storage or models", () => {
    const pkg = JSON.parse(
      readFileSync(join(webRoot, "package.json"), "utf8"),
    ) as {
      dependencies?: Record<string, string>;
      devDependencies?: Record<string, string>;
    };
    const names = Object.keys({ ...pkg.dependencies, ...pkg.devDependencies });
    expect(
      names.filter((name) => backendOnly.some((rule) => rule.test(name))),
    ).toEqual([]);
  });
});

describe("the checks themselves", () => {
  const parse = (text: string) =>
    ts.createSourceFile(
      "x.ts",
      text,
      ts.ScriptTarget.Latest,
      true,
      ts.ScriptKind.TS,
    );

  it("finds a Server Action at the top of a file and inside a function", () => {
    expect(
      directives(parse(`"use server";\nexport async function a() {}`)),
    ).toContain("use server");
    expect(
      directives(parse(`export async function a() {\n  "use server";\n}`)),
    ).toContain("use server");
  });

  it("does not mistake a string that is not a directive for one", () => {
    expect(directives(parse(`const x = "use server";`))).toEqual([]);
    expect(directives(parse(`call("use server");`))).toEqual([]);
  });

  it("finds both ways of reading the environment", () => {
    expect(
      environmentReads(parse(`process.env.SECRET; process.env["OTHER"];`)),
    ).toEqual(["SECRET", `"OTHER"`]);
  });

  it("names a backend client and lets an ordinary package through", () => {
    expect(backendOnly.some((rule) => rule.test("@aws-sdk/client-s3"))).toBe(
      true,
    );
    expect(backendOnly.some((rule) => rule.test("pg"))).toBe(true);
    expect(backendOnly.some((rule) => rule.test("pgp-lite"))).toBe(false);
    expect(backendOnly.some((rule) => rule.test("@tanstack/react-query"))).toBe(
      false,
    );
  });
});
