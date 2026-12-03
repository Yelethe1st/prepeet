import type { components } from "@contracts";

import { apiFetch } from "@/lib/api/client";

/**
 * The evidence bank's calls (PRO-05): the candidate's own written-up
 * examples. Beside the profile feature because the bank is part of the
 * profile screen, in its own module because it is its own resource.
 */

export type EvidenceExample = components["schemas"]["EvidenceExample"];
export type EvidenceExampleInput =
  components["schemas"]["EvidenceExampleInput"];

/** The caller's examples, most recently changed first. */
export async function listExamples(): Promise<EvidenceExample[]> {
  const body =
    await apiFetch<components["schemas"]["EvidenceExampleList"]>(
      "/me/evidence-bank",
    );
  return body.examples;
}

/** Write a new example. Only the title is required. */
export async function createExample(
  input: EvidenceExampleInput,
): Promise<EvidenceExample> {
  return apiFetch<EvidenceExample>("/me/evidence-bank", {
    method: "POST",
    body: input,
  });
}

/** Rewrite an example in place. */
export async function updateExample(
  exampleId: string,
  input: EvidenceExampleInput,
): Promise<EvidenceExample> {
  return apiFetch<EvidenceExample>(`/me/evidence-bank/${exampleId}`, {
    method: "PUT",
    body: input,
  });
}

/** Delete an example. Nothing else changes. */
export async function deleteExample(exampleId: string): Promise<void> {
  await apiFetch<void>(`/me/evidence-bank/${exampleId}`, {
    method: "DELETE",
  });
}

/**
 * Every competency the catalogue names, once each, alphabetically: what
 * the form offers to file an example under. Names rather than identifiers,
 * because the filing is a label the candidate reads and nothing joins on.
 */
export async function listCompetencies(): Promise<string[]> {
  const body =
    await apiFetch<components["schemas"]["RoleList"]>("/catalog/roles");
  const names = new Set(body.roles.flatMap((role) => role.competencies));
  return [...names].sort((a, b) => a.localeCompare(b));
}
