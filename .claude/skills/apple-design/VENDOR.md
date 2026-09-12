# Vendored: apple-design

Upstream: https://github.com/dickwu/apple-design-skill
Commit: da2da6dd03aacf06da3fecf205347601d38bb141
Vendored: 2026-09-13

Vendored rather than referenced because a skill has to be on disk to be loaded, and because a
review should cite the same words next month as it does today. Apple changes HIG pages; upstream
regenerates from them. Pinning the commit means a finding traceable to a quote stays traceable.

## What was left out

`.cursorrules`, `.gitignore` and `AGENTS.md` are the upstream repository's own editor and agent
configuration, and none of them are part of the skill.

## Local changes

Two, both in `SKILL.md`.

The `## Using this in Prepeet (local addition)` section appended below a horizontal rule.
Everything above that rule is upstream verbatim apart from the second change.

Four lines added to the end of the frontmatter `description`, naming web interfaces and this
repository. The description is what decides whether the skill is reached for at all, and upstream's
names iOS, macOS and four native frameworks. A skill that never triggers on a Next.js screen is a
skill we vendored and never used.

## Updating

`scripts/pull-hig.mjs` regenerates `references/` from developer.apple.com. Prefer re-vendoring from
upstream at a newer commit and re-applying the local section, so the diff shows what Apple changed
rather than what we changed.
