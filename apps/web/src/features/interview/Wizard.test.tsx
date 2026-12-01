import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";

import { Wizard } from "./Wizard";
import * as api from "./api";
import * as requirementsApi from "@/lib/api/requirements";
import type { PersonalRequirement } from "@/lib/api/requirements";
import { STEPS, type Catalogue } from "./rules";

vi.mock("./api");
vi.mock("@/lib/api/requirements");

/**
 * The wizard, from the outside: steps addressable and restorable, entered
 * data preserved through refusals, focus moved to the first problem, and the
 * submission built from the catalogue's own vocabulary. The pure rules are
 * wizard.ts's suite; what is asserted here is the behaviour around them.
 */

const catalogue: Catalogue = {
  disciplines: [
    { id: "software-engineering", name: "Software engineering" },
    { id: "nursing", name: "Nursing" },
  ],
  roles: [
    {
      id: "rl_swe",
      discipline: "software-engineering",
      title: "Senior Backend Engineer",
      organisation: "Product company",
      competencies: ["Systems design"],
      shapes: ["shape_behavioural", "shape_technical"],
    },
    {
      id: "rl_rn",
      discipline: "nursing",
      title: "Registered Nurse",
      organisation: "Health system",
      competencies: ["Clinical reasoning"],
      shapes: ["shape_panel"],
    },
  ],
  shapes: [
    {
      id: "shape_behavioural",
      name: "Behavioural",
      description: "Competency questions.",
      minutes: [15, 25, 40],
    },
    {
      id: "shape_technical",
      name: "Technical deep-dive",
      description: "Verbal reasoning.",
      minutes: [25, 40],
    },
    {
      id: "shape_panel",
      name: "Panel simulation",
      description: "Rotating viewpoints.",
      minutes: [40, 60],
    },
  ],
  personas: [
    {
      id: "per_ama",
      name: "Ama",
      style: "Warm and structured",
      voice: "v",
      description: "Gentle.",
      best_for: "First sessions",
      shapes: [],
    },
    {
      id: "per_lena",
      name: "Lena",
      style: "Panel chair",
      voice: "v",
      description: "Formal.",
      best_for: "Panels",
      shapes: ["shape_panel"],
    },
  ],
};

const consent = {
  version: "1.0.0",
  title: "What we keep from this session",
  statements: [
    "This is a practice session. The recording, transcript and scores are visible only to you.",
    "Either way, you agree to recording once more on the device-check screen.",
  ],
  choices: {
    audio_and_transcript: {
      label: "The audio and the transcript",
      explanation: "Needed for replay and for delivery coaching.",
    },
    transcript_only: {
      label: "The transcript only",
      explanation: "Audio is discarded the moment the session ends.",
      forfeits: [
        "Replay of this session",
        "Delivery measurement for this session",
      ],
    },
  },
};

function renderWizard(initial?: {
  step?: number;
  selection?: Record<string, string>;
}) {
  vi.mocked(api.fetchCatalogue).mockResolvedValue(catalogue);
  vi.mocked(api.fetchPracticeConsent).mockResolvedValue(consent);
  return render(
    <Wizard
      initialStep={initial?.step}
      initialSelection={initial?.selection}
    />,
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    },
  );
}

beforeEach(() => {
  // No requirements unless a test says otherwise: the ordinary candidate.
  vi.mocked(requirementsApi.listRequirements).mockResolvedValue([]);
});

afterEach(() => {
  vi.mocked(api.fetchCatalogue).mockReset();
  vi.mocked(api.fetchPracticeConsent).mockReset();
  vi.mocked(api.createInterview).mockReset();
  vi.mocked(requirementsApi.listRequirements).mockReset();
});

describe("the steps", () => {
  it("announces loading, then opens on the role step", async () => {
    renderWizard();

    expect(screen.getByRole("status")).toHaveTextContent(
      /loading the catalogue/i,
    );
    expect(
      await screen.findByRole("heading", { name: /^role$/i }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("radio", { name: /senior backend engineer/i }),
    ).toBeInTheDocument();
    // Nothing is hardcoded: the nursing role from the catalogue is offered too.
    expect(
      screen.getByRole("radio", { name: /registered nurse/i }),
    ).toBeInTheDocument();
  });

  it("refuses to advance without a choice, says why, and moves focus to the problem", async () => {
    renderWizard();
    const user = userEvent.setup();

    await user.click(await screen.findByRole("button", { name: /continue/i }));

    const problem = screen.getByText(/choose a role to continue/i);
    expect(problem).toBeInTheDocument();
    expect(problem).toHaveFocus();
    expect(
      screen.getByRole("heading", { name: /^role$/i }),
    ).toBeInTheDocument();
  });

  it("walks forward, offering only what the previous choices allow", async () => {
    renderWizard();
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole("radio", { name: /registered nurse/i }),
    );
    await user.click(screen.getByRole("button", { name: /continue/i }));

    // The nursing role offers only the panel shape.
    expect(
      await screen.findByRole("heading", { name: /interview shape/i }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("radio", { name: /panel simulation/i }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("radio", { name: /technical deep-dive/i }),
    ).not.toBeInTheDocument();
  });

  it("restores an addressed step with its selection intact", async () => {
    renderWizard({
      step: 3,
      selection: { role: "rl_rn", shape: "shape_panel" },
    });

    expect(
      await screen.findByRole("heading", { name: /interviewer/i }),
    ).toBeInTheDocument();
    // Lena runs panels; Ama is unrestricted. Both offered.
    expect(screen.getByRole("radio", { name: /lena/i })).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: /ama/i })).toBeInTheDocument();
    // Going back shows the earlier choice still made.
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: /back/i }));
    expect(
      screen.getByRole("radio", { name: /panel simulation/i }),
    ).toBeChecked();
  });
});

describe("review and creation", () => {
  async function walkToReview(user: ReturnType<typeof userEvent.setup>) {
    await user.click(
      await screen.findByRole("radio", { name: /senior backend engineer/i }),
    );
    await user.click(screen.getByRole("button", { name: /continue/i }));
    await user.click(
      await screen.findByRole("radio", { name: /technical deep-dive/i }),
    );
    await user.click(screen.getByRole("button", { name: /continue/i }));
    await user.click(await screen.findByRole("radio", { name: /ama/i }));
    await user.click(screen.getByRole("button", { name: /continue/i }));
    await user.click(await screen.findByRole("radio", { name: /40 minutes/i }));
    await user.click(screen.getByRole("button", { name: /continue/i }));
    // The job description, skipped: it is optional and most people will.
    await screen.findByRole("group", { name: /job you are preparing for/i });
    await user.click(screen.getByRole("button", { name: /continue/i }));
    await screen.findByRole("heading", { name: /review/i });
  }

  it("submits the selection with its discipline, and reports the composing session", async () => {
    vi.mocked(api.createInterview).mockResolvedValue({
      id: "00000000-0000-7000-8000-0000000000e1",
      mode: "practice",
      state: "composing",
      config: {
        discipline: "software-engineering",
        role: "rl_swe",
        shape: "shape_technical",
        minutes: 40,
        persona: "per_ama",
      },
      recording_preference: "audio_and_transcript",
      consent_version: "1.0.0",
      created_at: "2026-08-25T10:00:00Z",
    });
    renderWizard();
    const user = userEvent.setup();

    await walkToReview(user);
    // getAllBy: the setup summary beside the step names the role too, which is
    // the point of it. What matters here is that the review states the choice,
    // not that it is stated exactly once on the page.
    expect(
      screen.getAllByText(/senior backend engineer/i).length,
    ).toBeGreaterThan(0);
    const submit = screen.getByRole("button", { name: /start composing/i });
    // A11Y-01: the journey's terminal control is the prototype's btn-lg, a
    // 44px-plus target, not the 40px default.
    expect(submit.className).toContain("min-h-12");
    await user.click(submit);

    expect(api.createInterview).toHaveBeenCalledWith({
      mode: "practice",
      discipline: "software-engineering",
      role: "rl_swe",
      shape: "shape_technical",
      minutes: 40,
      persona: "per_ama",
      recording: {
        preference: "audio_and_transcript",
        consent_version: "1.0.0",
      },
    });
    expect(await screen.findByText(/being composed/i)).toBeInTheDocument();
  });

  it("shows the consent text beside the choice, and audio is the prototype's default", async () => {
    renderWizard();
    const user = userEvent.setup();

    await walkToReview(user);

    expect(
      screen.getByText(/what we keep from this session/i),
    ).toBeInTheDocument();
    expect(screen.getByText(/visible only to you/i)).toBeInTheDocument();
    expect(
      screen.getByText(/once more on the device-check screen/i),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("radio", { name: /audio and the transcript/i }),
    ).toBeChecked();
  });

  it("choosing transcript-only names what it forfeits, visibly", async () => {
    vi.mocked(api.createInterview).mockResolvedValue({
      id: "00000000-0000-7000-8000-0000000000e1",
      mode: "practice",
      state: "composing",
      config: {
        discipline: "software-engineering",
        role: "rl_swe",
        shape: "shape_technical",
        minutes: 40,
        persona: "per_ama",
      },
      recording_preference: "transcript_only",
      consent_version: "1.0.0",
      created_at: "2026-08-26T10:00:00Z",
    });
    renderWizard();
    const user = userEvent.setup();

    await walkToReview(user);
    await user.click(screen.getByRole("radio", { name: /transcript only/i }));

    // The second criterion: the forfeit is named at the moment of choosing,
    // not implied - replay and delivery measurement, by name.
    expect(screen.getByText(/you are choosing to lose/i)).toBeInTheDocument();
    expect(screen.getByText(/replay of this session/i)).toBeInTheDocument();
    expect(screen.getByText(/delivery measurement/i)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /start composing/i }));
    expect(api.createInterview).toHaveBeenCalledWith(
      expect.objectContaining({
        recording: { preference: "transcript_only", consent_version: "1.0.0" },
      }),
    );
  });

  it("a stale consent refusal stays on review with the current text refetched", async () => {
    vi.mocked(api.createInterview).mockRejectedValue(
      new ApiError({
        status: 400,
        message: "Some of the details were not accepted.",
        fieldErrors: {
          "recording.consent_version":
            "The consent text has changed since it was shown. Review the current text and choose again.",
        },
      }),
    );
    renderWizard();
    const user = userEvent.setup();

    await walkToReview(user);
    vi.mocked(api.fetchPracticeConsent).mockClear();
    await user.click(screen.getByRole("button", { name: /start composing/i }));

    expect(
      await screen.findByText(/consent text has changed/i),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: /review/i }),
    ).toBeInTheDocument();
    await waitFor(() => expect(api.fetchPracticeConsent).toHaveBeenCalled());
  });

  it("returns to the refused field's own step with everything preserved and the error focused", async () => {
    vi.mocked(api.createInterview).mockRejectedValue(
      new ApiError({
        status: 400,
        message: "Some of the details were not accepted.",
        fieldErrors: {
          persona: "That interviewer does not run the chosen interview shape.",
        },
      }),
    );
    renderWizard();
    const user = userEvent.setup();

    await walkToReview(user);
    await user.click(screen.getByRole("button", { name: /start composing/i }));

    // Back on the interviewer step, refusal focused, choices intact.
    expect(
      await screen.findByRole("heading", { name: /interviewer/i }),
    ).toBeInTheDocument();
    const problem = screen.getByText(
      /does not run the chosen interview shape/i,
    );
    await waitFor(() => expect(problem).toHaveFocus());
    expect(screen.getByRole("radio", { name: /ama/i })).toBeChecked();
    await user.click(screen.getByRole("button", { name: /back/i }));
    expect(
      screen.getByRole("radio", { name: /technical deep-dive/i }),
    ).toBeChecked();
  });
});

describe("the job description", () => {
  /**
   * The step exists and skipping it is a normal path, not an edge case. Most
   * people will skip it, and the wizard has to feel the same for them.
   */
  it("can be skipped, and the interview is still creatable", async () => {
    renderWizard({
      step: 5,
      selection: {
        role: "rl_swe",
        shape: "shape_behavioural",
        persona: "per_ama",
        minutes: "25",
      },
    });
    const user = userEvent.setup();

    expect(
      await screen.findByRole("group", { name: /job you are preparing for/i }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /continue/i }));

    // Review, reached without typing anything. Named exactly: the stepper's
    // last step is "Review and start", so a loose match finds that too.
    expect(
      await screen.findByRole("button", { name: /start composing/i }),
    ).toBeInTheDocument();
  });

  /**
   * The narrowing worry, answered on the screen rather than in a help centre.
   * Somebody pasting an advert needs to know it will not quietly remove
   * competencies from their practice, because if it did they would have no
   * way to find out what they were not asked.
   */
  it("says what a description does and does not do", async () => {
    renderWizard({
      step: 5,
      selection: {
        role: "rl_swe",
        shape: "shape_behavioural",
        persona: "per_ama",
        minutes: "25",
      },
    });

    expect(await screen.findByText(/optional/i)).toBeInTheDocument();
    expect(
      screen.getByText(/does not change which competencies are covered/i),
    ).toBeInTheDocument();
  });
});

/**
 * The prototype's wizard, which this was only structurally.
 *
 * It had the six steps, the addressable URL and the validation; what it did not
 * have was any of the things that make a six-step form tolerable. The stepper
 * was an inline run of text, the options were bordered rows with a native radio
 * in them, there was no way to find a role among a growing library, and nothing
 * showed what had been chosen so far without walking back through it.
 */
describe("the stepper", () => {
  it("numbers the steps and marks where you are", async () => {
    renderWizard();
    await screen.findByRole("heading", { name: /role/i });

    const steps = within(
      screen.getByRole("navigation", { name: /setup progress/i }),
    ).getAllByRole("listitem");

    expect(steps).toHaveLength(STEPS.length);
    expect(steps[0]).toHaveAttribute("aria-current", "step");
    expect(steps[1]).not.toHaveAttribute("aria-current");
  });

  /**
   * A step already answered is a step somebody may go back to. Walking back
   * through "Back" four times to change a role is the reason a stepper is
   * clickable in the prototype.
   */
  it("lets somebody go back to a step they have already passed", async () => {
    renderWizard({
      step: 3,
      selection: { role: "rl_swe", shape: "shape_technical" },
    });
    await screen.findByRole("heading", { name: /interviewer/i });

    await userEvent.click(
      screen.getByRole("button", { name: /step 1: role/i }),
    );

    expect(
      await screen.findByRole("heading", { name: /^role$/i }),
    ).toBeInTheDocument();
  });

  /**
   * Forward is the one direction a stepper must not offer. Step four has not
   * been validated when you are on step one, and jumping there would skip the
   * check that step three exists to make.
   */
  it("does not offer a step that has not been reached", async () => {
    renderWizard();
    await screen.findByRole("heading", { name: /^role$/i });

    expect(
      screen.getByRole("button", { name: /step 4: length/i }),
    ).toBeDisabled();
  });
});

describe("finding a role", () => {
  it("filters the library as somebody types", async () => {
    renderWizard();
    await screen.findByText("Senior Backend Engineer");

    await userEvent.type(screen.getByRole("searchbox"), "nurse");

    expect(screen.getByText("Registered Nurse")).toBeInTheDocument();
    expect(
      screen.queryByText("Senior Backend Engineer"),
    ).not.toBeInTheDocument();
  });

  /** Matching on the words a person would actually search by. */
  it("matches a competency as well as a title", async () => {
    renderWizard();
    await screen.findByText("Senior Backend Engineer");

    await userEvent.type(screen.getByRole("searchbox"), "clinical");

    expect(screen.getByText("Registered Nurse")).toBeInTheDocument();
  });

  it("says how many roles are on offer", async () => {
    renderWizard();

    expect(await screen.findByText(/2 roles across 2 domains/i)).toBeVisible();
  });

  /**
   * A search with no results is a state, not an empty page: the way out is the
   * thing that clears it.
   */
  it("offers a way out of a search that matches nothing", async () => {
    renderWizard();
    await screen.findByText("Senior Backend Engineer");

    await userEvent.type(screen.getByRole("searchbox"), "astronaut");
    expect(screen.getByText(/no roles match that search/i)).toBeVisible();

    await userEvent.click(
      screen.getByRole("button", { name: /clear search/i }),
    );

    expect(screen.getByText("Senior Backend Engineer")).toBeInTheDocument();
  });

  /**
   * A filtered-out role stays chosen. The search narrows what is shown and
   * decides nothing, and a selection silently dropped by typing would be a
   * wizard that forgets what it was told.
   */
  it("keeps a chosen role that the search has filtered away", async () => {
    renderWizard({ selection: { role: "rl_swe" } });
    // The role is already chosen, so the summary names it too. Wait on the
    // option in the list rather than on the words anywhere on the page.
    const list = await screen.findByRole("group", { name: /role/i });
    await within(list).findByText("Senior Backend Engineer");

    await userEvent.type(screen.getByRole("searchbox"), "nurse");

    // Gone from the list it was chosen in, and still the chosen role: the
    // summary still names it, and the wizard still advances.
    expect(
      within(screen.getByRole("group", { name: /role/i })).queryByText(
        "Senior Backend Engineer",
      ),
    ).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: /continue/i }));

    expect(
      await screen.findByRole("heading", { name: /interview shape/i }),
    ).toBeInTheDocument();
  });
});

describe("the setup summary", () => {
  it("shows what has been chosen so far", async () => {
    renderWizard({
      step: 3,
      selection: { role: "rl_swe", shape: "shape_technical" },
    });
    await screen.findByRole("heading", { name: /interviewer/i });

    const summary = screen.getByTestId("setup-summary");
    expect(summary).toHaveTextContent("Senior Backend Engineer");
    expect(summary).toHaveTextContent("Technical deep-dive");
  });

  /**
   * Absent rather than blank. A row reading "Interviewer: —" is a row claiming
   * a question has been answered with nothing.
   */
  it("leaves out what has not been chosen", async () => {
    renderWizard();
    await screen.findByRole("heading", { name: /^role$/i });

    expect(screen.getByTestId("setup-summary")).not.toHaveTextContent(
      /interviewer/i,
    );
  });

  it("says how far through the setup somebody is", async () => {
    renderWizard({ step: 2, selection: { role: "rl_swe" } });

    expect(
      await screen.findByText(`Step 2 of ${STEPS.length}`),
    ).toBeInTheDocument();
  });
});

/**
 * Personal requirements, chosen for this session (PRG-06).
 *
 * Only the candidate's active requirements are offered, each with the
 * criteria it resolved to, so they choose what a session looks for knowing
 * what that means. At most three, and choosing none is the ordinary path.
 */
describe("what this session should look for", () => {
  function requirement(
    id: string,
    intent: string,
    status: PersonalRequirement["status"] = "active",
  ): PersonalRequirement {
    return {
      id,
      intent,
      status,
      version: 1,
      criteria: [
        {
          id: "greeting",
          statement: `Criterion for ${intent}.`,
          observable: "Something observable.",
        },
      ],
      created_at: "2026-11-30T09:00:00Z",
    };
  }

  const atJobStep = {
    step: 5,
    selection: {
      role: "rl_swe",
      shape: "shape_technical",
      persona: "per_ama",
      minutes: "40",
    },
  };

  it("offers only active requirements, with what each looks for", async () => {
    vi.mocked(requirementsApi.listRequirements).mockResolvedValue([
      requirement("00000000-0000-7000-8000-0000000000a1", "Greet properly"),
      requirement(
        "00000000-0000-7000-8000-0000000000a2",
        "Ask questions",
        "draft",
      ),
      requirement(
        "00000000-0000-7000-8000-0000000000a3",
        "Close well",
        "paused",
      ),
    ]);
    renderWizard(atJobStep);

    const group = await screen.findByRole("group", {
      name: /what this session should look for/i,
    });
    expect(
      await within(group).findByRole("checkbox", { name: /greet properly/i }),
    ).toBeInTheDocument();
    expect(
      within(group).getByText(/criterion for greet properly/i),
    ).toBeInTheDocument();
    expect(
      within(group).queryByRole("checkbox", { name: /ask questions/i }),
    ).toBeNull();
    expect(
      within(group).queryByRole("checkbox", { name: /close well/i }),
    ).toBeNull();
  });

  it("sends the chosen requirements with the interview", async () => {
    vi.mocked(requirementsApi.listRequirements).mockResolvedValue([
      requirement("00000000-0000-7000-8000-0000000000a1", "Greet properly"),
    ]);
    vi.mocked(api.createInterview).mockResolvedValue({
      id: "00000000-0000-7000-8000-0000000000e1",
      mode: "practice",
      state: "composing",
      config: {
        discipline: "software-engineering",
        role: "rl_swe",
        shape: "shape_technical",
        minutes: 40,
        persona: "per_ama",
      },
      recording_preference: "audio_and_transcript",
      consent_version: "1.0.0",
      created_at: "2026-08-25T10:00:00Z",
    });
    renderWizard(atJobStep);
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole("checkbox", { name: /greet properly/i }),
    );
    await user.click(screen.getByRole("button", { name: /continue/i }));
    await user.click(
      await screen.findByRole("button", { name: /start composing/i }),
    );

    await waitFor(() =>
      expect(vi.mocked(api.createInterview)).toHaveBeenCalledWith(
        expect.objectContaining({
          requirement_ids: ["00000000-0000-7000-8000-0000000000a1"],
        }),
      ),
    );
  });

  it("sends no requirements when none were chosen", async () => {
    vi.mocked(api.createInterview).mockResolvedValue({
      id: "00000000-0000-7000-8000-0000000000e1",
      mode: "practice",
      state: "composing",
      config: {
        discipline: "software-engineering",
        role: "rl_swe",
        shape: "shape_technical",
        minutes: 40,
        persona: "per_ama",
      },
      recording_preference: "audio_and_transcript",
      consent_version: "1.0.0",
      created_at: "2026-08-25T10:00:00Z",
    });
    renderWizard(atJobStep);
    const user = userEvent.setup();

    await screen.findByRole("group", {
      name: /what this session should look for/i,
    });
    await user.click(screen.getByRole("button", { name: /continue/i }));
    await user.click(
      await screen.findByRole("button", { name: /start composing/i }),
    );

    await waitFor(() =>
      expect(vi.mocked(api.createInterview)).toHaveBeenCalled(),
    );
    expect(
      vi.mocked(api.createInterview).mock.calls[0]?.[0],
    ).not.toHaveProperty("requirement_ids");
  });

  it("allows at most three", async () => {
    vi.mocked(requirementsApi.listRequirements).mockResolvedValue(
      ["One", "Two", "Three", "Four"].map((name, index) =>
        requirement(`00000000-0000-7000-8000-0000000000b${index}`, name),
      ),
    );
    renderWizard(atJobStep);
    const user = userEvent.setup();

    for (const name of ["One", "Two", "Three"]) {
      await user.click(
        await screen.findByRole("checkbox", { name: new RegExp(`^${name}`) }),
      );
    }
    expect(screen.getByRole("checkbox", { name: /^Four/ })).toBeDisabled();
    expect(screen.getByRole("checkbox", { name: /^One/ })).toBeEnabled();
  });

  it("points to where requirements are written when there are none to choose", async () => {
    renderWizard(atJobStep);

    const group = await screen.findByRole("group", {
      name: /what this session should look for/i,
    });
    expect(
      await within(group).findByRole("link", {
        name: /write one on your goals page/i,
      }),
    ).toHaveAttribute("href", "/goals");
  });

  it("does not stop the interview when requirements cannot be read", async () => {
    // A refusal, so the query reports it at once rather than after the
    // retries a transient failure gets.
    vi.mocked(requirementsApi.listRequirements).mockRejectedValue(
      new ApiError({ status: 403, code: "FORBIDDEN", message: "no" }),
    );
    renderWizard(atJobStep);

    const group = await screen.findByRole("group", {
      name: /what this session should look for/i,
    });
    expect(
      await within(group).findByText(/could not be loaded/i),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /continue/i })).toBeEnabled();
  });
});
