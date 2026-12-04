import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";

import ts from "typescript";
import { describe, expect, it } from "vitest";

/**
 * A11Y-06: the content rules, enforced on the product's own copy.
 *
 * docs/product/content-rules.md says what to write and what not to. The
 * rules a machine can check without judgement are checked here, against
 * every string a person can read: string literals, template text and JSX
 * text in features/, app/ and shared/. Comments are not copy and are never
 * read, which is why this parses the source rather than grepping it.
 *
 * Each rule is narrow on purpose. "Poor" and "weak" are fine in "never as a
 * poor answer"; what is banned is copy that reads absence as weakness, so
 * the rule looks for that reading and lets a negation through. A rule that
 * flagged good copy would be switched off, and then it protects nothing.
 *
 * The five prohibited interpretations of confidence and coverage come from
 * ADR-0015 (DEC-12). The em dash rule is the house style: the product's
 * copy uses commas, colons and full stops.
 */

interface Rule {
  id: string;
  /** Where the rule is written down, for whoever trips it. */
  why: string;
  pattern: RegExp;
  /**
   * A match containing one of these is the rule being honoured, not broken.
   * Where the pattern names a `gap` group, only the words between the
   * subject and the judgement are read, because the subject itself can
   * contain a negation ("not reached") that says nothing about the reading.
   */
  allowedWhen?: RegExp;
  bad: string;
  good: string;
}

const negation = /\b(not|never|no|rather than|isn't|is not|instead of)\b/i;

const rules: Rule[] = [
  {
    id: "no-em-dash",
    why: "content-rules.md, house style: no em dashes in product copy",
    pattern: /—/,
    bad: "Nothing went wrong — this route is closed.",
    good: "Nothing went wrong: this route is closed.",
  },
  {
    id: "not-a-probability-of-success",
    why: "ADR-0015 prohibited interpretation 1: confidence is not a probability of job success",
    pattern:
      /\b(probability|likelihood|chance)s? (of|that you('ll| will)) (succeed|success|being hired|getting (the|this) (job|role)|get (the|this) (job|role))|\blikely to (succeed|be hired|get the (job|role))|\bhireab/i,
    allowedWhen: negation,
    bad: "You have a high probability of being hired for this role.",
    good: "Confidence says how much evidence there was, not how likely you are to be hired.",
  },
  {
    id: "not-a-ranking",
    why: "ADR-0015 prohibited interpretations 2 and 3: never ranked, never compared across people",
    pattern:
      /\bpercentile|\btop \d+ ?%|\bbetter than \d+ ?%|\branked (above|below|against|among)\b|\bcompared (to|with) other (candidates|applicants|people)\b/i,
    allowedWhen: negation,
    bad: "You scored in the top 10% of candidates this month.",
    good: "Compared with your own last three sessions, your pace was steadier.",
  },
  {
    id: "no-fabricated-precision",
    why: "ADR-0015 prohibited interpretation 5: no percentages or decimals on confidence",
    pattern:
      /\bconfiden\w*\b[^.]{0,40}?\d+(\.\d+)? ?%|\d+(\.\d+)? ?% confiden/i,
    bad: "Confidence: 87% on Debugging.",
    good: "Confidence: medium. Two answers spoke to this competency.",
  },
  {
    id: "absence-is-not-weakness",
    why: "ADR-0015 prohibited interpretation 4: insufficient evidence describes coverage, not quality",
    pattern:
      /\b(insufficient evidence|not assessable|unassessed|not reached)\b(?<gap>[^.]{0,60}?)\b(poor|weak|weakness|low score|failed|bad)\b/i,
    allowedWhen: negation,
    bad: "Design was not reached, which counts as a weak area.",
    good: "Design was not reached, so there is no reading of it yet, not a low one.",
  },
  {
    id: "unverified-is-not-false",
    why: "information-architecture.md content rules: unverified does not mean false",
    pattern:
      /\bunverified\b(?<gap>[^.]{0,40}?)\b(false|untrue|lie|lied|dishonest|fabricated|made up)\b/i,
    allowedWhen: negation,
    bad: "This claim is unverified and probably false.",
    good: "Unverified means the interview could not check it, not that it is untrue.",
  },
];

/** Every piece of text a person can read in one source file. */
function copyIn(source: string, fileName: string): string[] {
  const file = ts.createSourceFile(
    fileName,
    source,
    ts.ScriptTarget.Latest,
    true,
    fileName.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
  );
  const found: string[] = [];
  const visit = (node: ts.Node): void => {
    if (
      ts.isStringLiteral(node) ||
      ts.isNoSubstitutionTemplateLiteral(node) ||
      ts.isTemplateHead(node) ||
      ts.isTemplateMiddle(node) ||
      ts.isTemplateTail(node)
    ) {
      found.push(node.text);
    } else if (ts.isJsxText(node)) {
      found.push(node.text.replace(/\s+/g, " "));
    }
    ts.forEachChild(node, visit);
  };
  visit(file);
  return found;
}

/** What a rule says about one piece of text: the offending match, if any. */
function breaks(rule: Rule, text: string): string | null {
  const match = rule.pattern.exec(text);
  if (!match) {
    return null;
  }
  if (rule.allowedWhen?.test(match.groups?.gap ?? match[0])) {
    return null;
  }
  return match[0];
}

// Vitest runs from apps/web; the jsdom environment gives import.meta an
// http URL, so the source root is found from the working directory.
const root = join(process.cwd(), "src");

function sourceFiles(dir: string): string[] {
  const files: string[] = [];
  for (const entry of readdirSync(dir)) {
    const path = join(dir, entry);
    if (statSync(path).isDirectory()) {
      files.push(...sourceFiles(path));
    } else if (
      /\.(ts|tsx)$/.test(entry) &&
      !/\.test\.(ts|tsx)$/.test(entry) &&
      !entry.endsWith(".d.ts")
    ) {
      files.push(path);
    }
  }
  return files;
}

const files = ["features", "app", "shared"].flatMap((dir) =>
  sourceFiles(join(root, dir)),
);

describe("each rule", () => {
  for (const rule of rules) {
    it(`${rule.id} catches what it is for and lets the right copy through`, () => {
      expect(breaks(rule, rule.bad), rule.bad).not.toBeNull();
      expect(breaks(rule, rule.good), rule.good).toBeNull();
    });
  }
});

describe("the product's copy", () => {
  it("is read from every source file, not from none", () => {
    // A path mistake that found no files would pass every rule below.
    expect(files.length).toBeGreaterThan(100);
  });

  for (const rule of rules) {
    it(`keeps ${rule.id}`, () => {
      const broken: string[] = [];
      for (const file of files) {
        for (const text of copyIn(readFileSync(file, "utf8"), file)) {
          const match = breaks(rule, text);
          if (match) {
            broken.push(`${relative(root, file)}: "${match}"`);
          }
        }
      }
      expect(broken, rule.why).toEqual([]);
    });
  }
});
