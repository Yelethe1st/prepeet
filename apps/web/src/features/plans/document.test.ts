import { describe, expect, it } from "vitest";

import {
  editableNumbers,
  nextVersion,
  requiredFallbacks,
  withFallback,
  withNumber,
  type PlanBody,
} from "./document";

/**
 * The plan document the authoring form edits.
 *
 * Pure, because the review is taken against whatever this produces and a bug
 * here would be a plan that reads correctly on the screen and validates as
 * something else.
 */

function body(): PlanBody {
  return {
    schema_version: "2.0",
    shape: "shape_screen",
    time: {
      target_minutes: 25,
      close_reserve_seconds: 120,
      max_overrun_seconds: 300,
    },
    stages: [
      { id: "intro", kind: "opening", min_questions: 1, max_questions: 1 },
      {
        id: "depth",
        kind: "coverage",
        min_questions: 2,
        max_questions: 8,
        max_follow_ups_per_topic: 3,
        coverage_from_role: {
          required: true,
          minimum_opportunities_each: 1,
          max_items: 4,
          exploration_dimensions: ["specific_example", "reasoning"],
        },
      },
      {
        id: "their_questions",
        kind: "candidate_questions",
        min_questions: 0,
        max_questions: 1,
      },
      { id: "close", kind: "closing", min_questions: 0, max_questions: 0 },
    ],
    fallback_templates: {
      opening: "Tell me about a piece of work you led.",
      specific_example: "Could you ground that in one example?",
      reasoning: "What led you to that decision?",
      close: "Thank you, your interview is complete.",
    },
  };
}

describe("the editable numbers", () => {
  it("offers the clock and every coverage stage's limits", () => {
    const fields = editableNumbers(body());
    const paths = fields.map((field) => field.path);

    expect(paths).toContain("time.target_minutes");
    expect(paths).toContain("time.close_reserve_seconds");
    expect(paths).toContain("stages.1.max_questions");
    expect(paths).toContain("stages.1.max_follow_ups_per_topic");
    expect(paths).toContain("stages.1.coverage_from_role.max_items");
  });

  /**
   * A plan's numbers look interchangeable and are not. Raising a stage's
   * question limit lengthens the interview; raising how many competencies it
   * takes changes what a candidate is assessed on. An administrator who cannot
   * tell those apart will reach for whichever is nearest.
   */
  it("says what changing each number does, not what it is called", () => {
    const fields = editableNumbers(body());

    const questions = fields.find(
      (field) => field.path === "stages.1.max_questions",
    );
    expect(questions?.help).toMatch(/longer, not broader/i);

    const competencies = fields.find(
      (field) => field.path === "stages.1.coverage_from_role.max_items",
    );
    expect(competencies?.help).toMatch(/never asked about the rest/i);
  });

  it("offers nothing for a stage that owes no coverage", () => {
    const fields = editableNumbers(body());

    expect(fields.some((field) => field.path.startsWith("stages.0."))).toBe(
      false,
    );
    expect(fields.some((field) => field.path.startsWith("stages.3."))).toBe(
      false,
    );
  });

  it("never offers a maximum below the stage's own minimum", () => {
    const fields = editableNumbers(body());
    const questions = fields.find(
      (field) => field.path === "stages.1.max_questions",
    );

    expect(questions?.min).toBe(2);
  });
});

describe("changing a number", () => {
  /**
   * The review is taken against a document, so mutating the one the form is
   * rendering would let a review describe a plan that is no longer on screen.
   */
  it("leaves the document it was given untouched", () => {
    const original = body();

    const changed = withNumber(original, "time.target_minutes", 40);

    expect(changed.time.target_minutes).toBe(40);
    expect(original.time.target_minutes).toBe(25);
  });

  it("reaches into a stage's coverage", () => {
    const changed = withNumber(
      body(),
      "stages.1.coverage_from_role.max_items",
      2,
    );

    expect(changed.stages[1]?.coverage_from_role?.max_items).toBe(2);
    expect(changed.stages[1]?.max_questions).toBe(8);
  });

  it("keeps every other field of the stage it touched", () => {
    const changed = withNumber(body(), "stages.1.max_questions", 10);

    expect(changed.stages[1]?.id).toBe("depth");
    expect(
      changed.stages[1]?.coverage_from_role?.exploration_dimensions,
    ).toEqual(["specific_example", "reasoning"]);
  });
});

describe("changing a fallback", () => {
  it("replaces one template and keeps the rest", () => {
    const changed = withFallback(
      body(),
      "reasoning",
      "Why that, and not the alternative?",
    );

    expect(changed.fallback_templates.reasoning).toBe(
      "Why that, and not the alternative?",
    );
    expect(changed.fallback_templates.opening).toBe(
      "Tell me about a piece of work you led.",
    );
  });

  it("leaves the original alone", () => {
    const original = body();

    withFallback(original, "reasoning", "changed");

    expect(original.fallback_templates.reasoning).toBe(
      "What led you to that decision?",
    );
  });
});

describe("the fallbacks a plan needs", () => {
  /**
   * Derived from the stages rather than from whatever the document carries, so
   * a template copied from a plan with more dimensions does not offer an
   * administrator words that will never be said.
   */
  it("comes from the stages, not from what happens to be written", () => {
    const stale = body();
    stale.fallback_templates.tradeoffs = "left over from another plan";

    expect(requiredFallbacks(stale)).toEqual([
      "opening",
      "specific_example",
      "reasoning",
      "close",
    ]);
  });

  it("is stable across calls", () => {
    expect(requiredFallbacks(body())).toEqual(requiredFallbacks(body()));
  });

  it("includes every obligation a stage names, because its words are its template", () => {
    // The platform holds a disclosure to its template verbatim and refuses
    // to end the interview while one is owed. An editor that did not ask
    // for the words would let an author publish an obligation nobody could
    // ever satisfy, and the refusal would arrive at the close of somebody's
    // interview rather than in the editor.
    const obligated = body();
    obligated.stages[0]!.required_obligations = ["recording-reminder"];

    expect(requiredFallbacks(obligated)).toContain("recording-reminder");
  });
});

describe("the suggested next version", () => {
  /**
   * It must never offer the version already published: the registry refuses
   * that, and the refusal would arrive after the author had finished editing.
   */
  it("moves past the version it was given", () => {
    expect(nextVersion("2.0.0")).toBe("2.0.1");
    expect(nextVersion("1.4.9")).toBe("1.4.10");
  });

  it("falls back to a first version for anything it cannot read", () => {
    expect(nextVersion("")).toBe("1.0.0");
    expect(nextVersion("draft")).toBe("1.0.0");
  });
});
