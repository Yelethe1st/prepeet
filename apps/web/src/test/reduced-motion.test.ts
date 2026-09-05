import { readFileSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

/**
 * Reduced motion affects appearance and nothing else.
 *
 * The first half is ordinary: honour the preference. The second half is the
 * one worth a test, because it is the mistake somebody makes while trying to
 * be helpful. A person who cannot tolerate motion has not asked to be given
 * less time to answer a question, and a turn detector that consulted the
 * preference would quietly hand them a different interview from everybody
 * else's.
 *
 * So nothing that decides when an answer has ended may read it at all.
 */

const src = join(process.cwd(), "src");

function filesUnder(directory: string): string[] {
  return readdirSync(directory).flatMap((entry) => {
    const path = join(directory, entry);
    if (statSync(path).isDirectory()) {
      return filesUnder(path);
    }
    return /\.(ts|tsx|css)$/.test(entry) ? [path] : [];
  });
}

describe("reduced motion", () => {
  it("is honoured for every animation, not only the skeletons", () => {
    // The reconnection spinner was uncovered, and it is the one that appears
    // at the moment somebody has just lost their connection mid-interview.
    const theme = readFileSync(join(src, "shared/styles/theme.css"), "utf8");

    expect(theme).toMatch(/@media \(prefers-reduced-motion: reduce\)/);
    const block = theme.slice(theme.indexOf("prefers-reduced-motion"));
    expect(block).toMatch(/animation-duration/);
    expect(block).toMatch(/transition-duration/);
  });

  it("is never read by anything that decides when a turn has ended", () => {
    // A source guard rather than a convention. The timing code has no reason
    // to know about a motion preference, and the day it does is the day
    // somebody's accommodation starts changing how long they are allowed to
    // think.
    const timingFiles = filesUnder(src).filter(
      (path) =>
        /\.(ts|tsx)$/.test(path) &&
        !path.includes(".test.") &&
        /(timeline|captions|recovery|live[/\\]api|rtc)/.test(path),
    );

    expect(timingFiles.length).toBeGreaterThan(0);
    for (const path of timingFiles) {
      const source = readFileSync(path, "utf8");
      expect(
        source,
        `${path} reads the motion preference, and timing must not`,
      ).not.toMatch(/prefers-reduced-motion|matchMedia/);
    }
  });
});
