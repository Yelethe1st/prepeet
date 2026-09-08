/**
 * The parts of a plan the authoring form edits, and how they map back onto the
 * document the server validates.
 *
 * Not the whole schema. Adding, removing or reordering stages changes what an
 * interview is rather than how much of it there is, and it is rarely what an
 * administrator wants: the common case is starting from a template and tuning
 * it for a workspace. So the form edits the numbers and the words, and the
 * stage structure comes from whatever was copied.
 *
 * Everything here is pure. The form renders it, the review endpoint judges the
 * document it produces, and neither of those has to know how a plan is shaped.
 */

/** A plan body, as the registry stores it. */
export interface PlanBody {
  schema_version: string;
  shape: string;
  time: {
    target_minutes: number;
    close_reserve_seconds: number;
    max_overrun_seconds: number;
  };
  stages: PlanStage[];
  fallback_templates: Record<string, string>;
}

export interface PlanStage {
  id: string;
  kind: "opening" | "coverage" | "candidate_questions" | "closing";
  min_questions: number;
  max_questions: number;
  max_follow_ups_per_topic?: number;
  required_obligations?: string[];
  coverage_from_role?: {
    required: boolean;
    minimum_opportunities_each: number;
    max_items: number;
    exploration_dimensions: string[];
  };
  coverage_items?: unknown[];
}

/**
 * One editable number, with what changing it does.
 *
 * The help is not decoration. A plan's numbers look interchangeable and are
 * not: raising a stage's question limit lengthens the interview, and raising
 * how many competencies it takes changes what a candidate is assessed on. An
 * administrator who cannot tell those apart will reach for whichever is
 * nearest.
 */
export interface EditableNumber {
  path: string;
  label: string;
  help: string;
  value: number;
  min: number;
  max: number;
}

/** The numbers the form offers, in the order they are read. */
export function editableNumbers(body: PlanBody): EditableNumber[] {
  const fields: EditableNumber[] = [
    {
      path: "time.target_minutes",
      label: "Interview length",
      help: "Minutes. What the candidate is told, and what everything below has to fit inside.",
      value: body.time.target_minutes,
      min: 5,
      max: 120,
    },
    {
      path: "time.close_reserve_seconds",
      label: "Time held back for closing",
      help: "Seconds no question may spend. An interview that runs out mid-answer is a worse experience than one that ends a question early.",
      value: body.time.close_reserve_seconds,
      min: 30,
      max: 600,
    },
  ];

  body.stages.forEach((stage, index) => {
    if (stage.kind !== "coverage") {
      return;
    }
    fields.push({
      path: `stages.${index}.max_questions`,
      label: `Questions available in "${stage.id}"`,
      help: "The ceiling for this stage, including follow-ups. Raising it makes the interview longer, not broader.",
      value: stage.max_questions,
      min: stage.min_questions,
      max: 30,
    });
    if (stage.max_follow_ups_per_topic !== undefined) {
      fields.push({
        path: `stages.${index}.max_follow_ups_per_topic`,
        label: `Follow-ups per topic in "${stage.id}"`,
        help: "How far the interviewer may probe one answer before moving on. This is what turns an answer into evidence.",
        value: stage.max_follow_ups_per_topic,
        min: 0,
        max: 10,
      });
    }
    if (stage.coverage_from_role) {
      fields.push({
        path: `stages.${index}.coverage_from_role.max_items`,
        label: `Competencies covered in "${stage.id}"`,
        help: "How many of the role's competencies this stage reaches. Lowering it means every candidate for a role is never asked about the rest.",
        value: stage.coverage_from_role.max_items,
        min: 0,
        max: 12,
      });
      fields.push({
        path: `stages.${index}.coverage_from_role.minimum_opportunities_each`,
        label: `Opportunities each competency is owed in "${stage.id}"`,
        help: "Distinct chances to speak to a competency, never how many questions must be asked about it.",
        value: stage.coverage_from_role.minimum_opportunities_each,
        min: 1,
        max: 5,
      });
    }
  });

  return fields;
}

/**
 * A copy of the body with one number changed.
 *
 * Immutable on purpose: the review is taken against a document, and mutating
 * the one the form is rendering would let a review describe a plan that is no
 * longer on the screen.
 */
export function withNumber(
  body: PlanBody,
  path: string,
  value: number,
): PlanBody {
  const next = structuredClone(body) as PlanBody;
  const segments = path.split(".");

  const leaf = segments[segments.length - 1];
  if (leaf === undefined) {
    // A path with no segments would otherwise write to `undefined` and lose
    // the change silently, which on this screen means an author believes they
    // changed what an interview asks and did not.
    return next;
  }

  let target: Record<string, unknown> = next as unknown as Record<
    string,
    unknown
  >;
  for (const segment of segments.slice(0, -1)) {
    const key = /^\d+$/.test(segment) ? Number(segment) : segment;
    target = (target as never)[key];
  }
  target[leaf] = value;
  return next;
}

/** A copy of the body with one fallback template changed. */
export function withFallback(
  body: PlanBody,
  name: string,
  text: string,
): PlanBody {
  const next = structuredClone(body) as PlanBody;
  next.fallback_templates = { ...next.fallback_templates, [name]: text };
  return next;
}

/**
 * The fallback templates this plan actually needs, in a stable order.
 *
 * Derived from the stages rather than from whatever the document happens to
 * carry, so a template copied from a plan with more dimensions does not offer
 * an administrator words that will never be said.
 */
export function requiredFallbacks(body: PlanBody): string[] {
  const needed: string[] = [];
  const add = (name: string) => {
    if (!needed.includes(name)) {
      needed.push(name);
    }
  };

  for (const stage of body.stages) {
    if (stage.kind === "opening") {
      add("opening");
    }
    if (stage.kind === "closing") {
      add("close");
    }
    for (const dimension of stage.coverage_from_role?.exploration_dimensions ??
      []) {
      add(dimension);
    }
    // An obligation's words are its template. The platform holds a
    // disclosure to them verbatim and refuses to end the interview while
    // one is owed, so a plan that names an obligation without them names
    // something nobody could ever say and an interview that could never end.
    for (const obligation of stage.required_obligations ?? []) {
      add(obligation);
    }
  }
  return needed;
}

/**
 * A new version string, one patch above the one given.
 *
 * Suggested rather than imposed: the author may be making a larger change and
 * should say so. What it must never do is offer the version already published,
 * because the registry refuses that and the refusal arrives after they have
 * finished editing.
 */
export function nextVersion(current: string): string {
  const parts = current.split(".");
  if (parts.length !== 3 || parts.some((part) => !/^\d+$/.test(part))) {
    return "1.0.0";
  }
  return `${parts[0]}.${parts[1]}.${Number(parts[2]) + 1}`;
}
