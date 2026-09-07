import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { axe } from "vitest-axe";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";

import { PlanLibraryScreen } from "./PlanLibraryScreen";
import type { PlanVersion } from "./api";

/**
 * The plan library, with the lifecycle.
 *
 * Two things this screen has to say that a version list usually does not.
 *
 * Which version is actually in use, because the newest is not it: a reference
 * can carry a published 2.0.0 that every campaign resolves and a draft 2.1.0
 * somebody is still writing, and showing the newest as "the plan" would tell
 * an administrator their unfinished edit was live.
 *
 * And why a button is absent, because an absent control with no explanation
 * reads as a bug and sends somebody looking for another way.
 */

const { fetchPlans, advancePlan } = vi.hoisted(() => ({
  fetchPlans: vi.fn(),
  advancePlan: vi.fn(),
}));

vi.mock("./api", () => ({ fetchPlans, advancePlan }));

const viewer = "00000000-0000-7000-8000-00000000u001";
const colleague = "00000000-0000-7000-8000-00000000u002";

function version(overrides: Partial<PlanVersion> = {}): PlanVersion {
  return {
    plan_id: "00000000-0000-7000-8000-0000000000f1",
    reference: "plan/acme-screen",
    version: "1.0.0",
    digest: "sha256:aaa",
    status: "published",
    template: false,
    drafted_by: colleague,
    drafted_at: "2026-09-01T10:00:00Z",
    ...overrides,
  } as PlanVersion;
}

function show() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(<PlanLibraryScreen viewerId={viewer} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
}

beforeEach(() => {
  fetchPlans.mockReset();
  advancePlan.mockReset();
  advancePlan.mockResolvedValue(version());
});

afterEach(() => {
  vi.clearAllMocks();
});

describe("which version is in use", () => {
  /**
   * The failure this screen exists to avoid. An unfinished draft shown as "the
   * plan" would tell an administrator their edit was live, and they would stop
   * working on it.
   */
  it("names the published version rather than the newest", async () => {
    fetchPlans.mockResolvedValue([
      version({
        version: "2.1.0",
        status: "draft",
        plan_id: "00000000-0000-7000-8000-0000000000f2",
      }),
      version({ version: "2.0.0", status: "published" }),
    ]);
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/version 2\.0\.0 is what new campaigns use/i),
      ).toBeInTheDocument(),
    );
  });

  it("says plainly when a plan has never been published", async () => {
    fetchPlans.mockResolvedValue([
      version({ version: "1.0.0", status: "draft" }),
    ]);
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/no campaign can use this yet/i),
      ).toBeInTheDocument(),
    );
  });

  it("shows the unfinished version as work in progress", async () => {
    fetchPlans.mockResolvedValue([
      version({
        version: "2.1.0",
        status: "draft",
        plan_id: "00000000-0000-7000-8000-0000000000f2",
      }),
      version({ version: "2.0.0", status: "published" }),
    ]);
    show();

    await waitFor(() =>
      expect(screen.getByText(/in progress/i)).toBeInTheDocument(),
    );
  });
});

describe("the lifecycle", () => {
  it("offers the one step the version can actually take", async () => {
    fetchPlans.mockResolvedValue([version({ status: "draft" })]);
    show();

    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /send for review/i }),
      ).toBeInTheDocument(),
    );
    expect(screen.queryByRole("button", { name: /^publish$/i })).toBeNull();
  });

  it("says what a step will do before it is pressed", async () => {
    fetchPlans.mockResolvedValue([version({ status: "approved" })]);
    show();

    await waitFor(() =>
      expect(
        screen.getByText(
          /interviews already running keep the version they started on/i,
        ),
      ).toBeInTheDocument(),
    );
  });

  /**
   * The registry refuses a publish whose actor drafted the version. A button
   * always refused for the one person most likely to press it is worse than no
   * button, so it is absent and the reason is given.
   */
  it("does not offer publication to the author, and says why", async () => {
    fetchPlans.mockResolvedValue([
      version({ status: "approved", drafted_by: viewer }),
    ]);
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/somebody else publishes it/i),
      ).toBeInTheDocument(),
    );
    expect(screen.queryByRole("button", { name: /^publish$/i })).toBeNull();
  });

  it("sends the step to the server when pressed", async () => {
    fetchPlans.mockResolvedValue([version({ status: "draft" })]);
    const user = userEvent.setup();
    show();

    await user.click(
      await screen.findByRole("button", { name: /send for review/i }),
    );

    await waitFor(() => expect(advancePlan).toHaveBeenCalled());
    expect(advancePlan.mock.calls[0]?.[1]).toBe("submit");
  });

  it("shows the server's refusal rather than swallowing it", async () => {
    fetchPlans.mockResolvedValue([version({ status: "published" })]);
    advancePlan.mockRejectedValue(
      new ApiError({
        status: 422,
        message:
          "This plan is still being used by 1 campaign(s): [Autumn graduates]",
      }),
    );
    const user = userEvent.setup();
    show();

    await user.click(await screen.findByRole("button", { name: /retire/i }));

    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(/autumn graduates/i),
    );
  });
});

describe("templates", () => {
  it("shows them, marked, and offers no lifecycle step", async () => {
    fetchPlans.mockResolvedValue([
      version({
        reference: "plan/shape_screen",
        template: true,
        status: "published",
      }),
    ]);
    show();

    await waitFor(() =>
      expect(screen.getByText(/nobody can change one/i)).toBeInTheDocument(),
    );
    expect(screen.queryByRole("button", { name: /retire/i })).toBeNull();
    expect(
      screen.getByRole("button", { name: /start from this/i }),
    ).toBeInTheDocument();
  });
});

describe("history", () => {
  /**
   * Every version stays readable, because "what was this candidate asked" has
   * to stay answerable after the plan has moved on.
   */
  it("keeps every version reachable behind a control", async () => {
    fetchPlans.mockResolvedValue([
      version({ version: "2.0.0", status: "published" }),
      version({
        version: "1.0.0",
        status: "deprecated",
        plan_id: "00000000-0000-7000-8000-0000000000f3",
        digest: "sha256:older",
      }),
    ]);
    const user = userEvent.setup();
    show();

    const toggle = await screen.findByRole("button", {
      name: /show every version/i,
    });
    expect(screen.queryByText("sha256:older")).toBeNull();

    await user.click(toggle);

    expect(screen.getByText("sha256:older")).toBeInTheDocument();
  });

  it("offers no lifecycle step from the history list", async () => {
    fetchPlans.mockResolvedValue([
      version({ version: "2.0.0", status: "published" }),
      version({
        version: "1.0.0",
        status: "draft",
        plan_id: "00000000-0000-7000-8000-0000000000f3",
      }),
    ]);
    const user = userEvent.setup();
    show();

    await user.click(
      await screen.findByRole("button", { name: /show every version/i }),
    );

    // One submit button, from the in-progress list, not two.
    expect(
      screen.getAllByRole("button", { name: /send for review/i }),
    ).toHaveLength(1);
  });
});

describe("when the library cannot be read", () => {
  it("says the running campaigns are unaffected", async () => {
    fetchPlans.mockRejectedValue(
      new ApiError({ status: 500, message: "boom" }),
    );
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/each pinned its plan when it opened/i),
      ).toBeInTheDocument(),
    );
  });
});

describe("accessibility", () => {
  it("has no violations", async () => {
    fetchPlans.mockResolvedValue([
      version({ version: "2.0.0", status: "published" }),
      version({
        version: "2.1.0",
        status: "draft",
        plan_id: "00000000-0000-7000-8000-0000000000f2",
      }),
    ]);
    const { container } = show();

    await waitFor(() =>
      expect(screen.getByText(/in use for new campaigns/i)).toBeInTheDocument(),
    );
    expect(await axe(container)).toHaveNoViolations();
  });
});
