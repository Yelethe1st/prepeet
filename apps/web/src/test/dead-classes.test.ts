import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";

import { describe, expect, it } from "vitest";

/**
 * No screen may carry a prototype class name that nothing in this application
 * defines.
 *
 * This is the bug that made the signed-in product look unfinished, and it is
 * invisible by construction. The prototype styles itself with class names:
 * `.page-header`, `.card`, `.btn btn-primary`, `.app-content`. The port styles
 * itself with Tailwind utilities. When a screen is written from the prototype's
 * markup, those names come with it, and Tailwind emits nothing for a class it
 * does not recognise and warns about nothing. The element renders with no
 * styling at all, the page still says the right words in the right order, and
 * every test passes.
 *
 * It had reached nineteen pages. Every page title in the application was body
 * text, every card was an undecorated div, and several primary buttons were
 * bare `<button>` elements. AuthCard's docblock records the same mistake on the
 * sign-in screens, found the same way: by looking at it.
 *
 * So the check is mechanical. Take the class names the prototype's stylesheets
 * define, subtract the handful this application also defines, and fail on any
 * that appear in a `className`. What is left is a name that does nothing, and
 * the fix is always the same: use the component, or use utilities.
 *
 * This cannot catch a mistyped utility (`bg-surfce`), which has no closed set
 * to check against. The browser suite is what catches those: an unstyled
 * element fails contrast, or the screenshot, or both.
 */

const web = process.cwd();
const src = resolve(web, "src");
const prototype = resolve(web, "../../screens/assets/css");
const styles = resolve(src, "shared/styles");

function filesUnder(directory: string, pattern: RegExp): string[] {
  return readdirSync(directory).flatMap((entry) => {
    const path = join(directory, entry);
    if (statSync(path).isDirectory()) return filesUnder(path, pattern);
    return pattern.test(entry) ? [path] : [];
  });
}

/** Every class name a stylesheet defines, from its selectors. */
function classesIn(css: string): Set<string> {
  return new Set(
    [...css.matchAll(/\.(-?[_a-zA-Z][\w-]*)/g)].map(
      (match) => match[1] as string,
    ),
  );
}

/**
 * Names that are both a prototype class and a real Tailwind utility, so seeing
 * one in a `className` says nothing about whether it was ported.
 *
 * Short and explicit on purpose. Each entry is a name this check gives up on,
 * and a long list would quietly give up on the whole check.
 */
const alsoUtilities = new Set([
  "truncate",
  "grid",
  "table",
  "block",
  "flex",
  "hidden",
  "sr-only",
  "visible",
  "fixed",
  "static",
  "container",
  "code",
  "group",
  "peer",
]);

describe("prototype class names", () => {
  it("are never left in a className with nothing defining them", () => {
    const prototypeClasses = new Set<string>();
    for (const sheet of filesUnder(prototype, /\.css$/)) {
      for (const name of classesIn(readFileSync(sheet, "utf8"))) {
        prototypeClasses.add(name);
      }
    }
    // A sanity check on the extraction itself: a regex that silently matched
    // nothing would make this test pass forever while checking nothing.
    expect(prototypeClasses.size).toBeGreaterThan(100);

    const defined = new Set<string>();
    for (const sheet of filesUnder(styles, /\.css$/)) {
      for (const name of classesIn(readFileSync(sheet, "utf8"))) {
        defined.add(name);
      }
    }

    const dead = new Set(
      [...prototypeClasses].filter(
        (name) => !defined.has(name) && !alsoUtilities.has(name),
      ),
    );

    const offences: string[] = [];
    for (const path of filesUnder(src, /\.tsx$/)) {
      if (path.includes(".test.")) continue;
      // Comments first. These components document the prototype rule they were
      // ported from, quoting the class name, and a check that read its own
      // explanation as an offence would be unfixable without deleting the
      // explanation.
      const source = readFileSync(path, "utf8")
        .replace(/\/\*[\s\S]*?\*\//g, "")
        .replace(/^\s*\/\/.*$/gm, "");

      const names = [...source.matchAll(/className="([^"{]*)"/g)].flatMap(
        (attribute) => (attribute[1] as string).split(/\s+/),
      );
      for (const name of names.filter((each) => dead.has(each))) {
        offences.push(`${relative(web, path)}: "${name}"`);
      }
    }

    expect(offences).toEqual([]);
  });
});
