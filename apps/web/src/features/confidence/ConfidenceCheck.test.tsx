import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";

import * as api from "./api";
import type { SessionConfidence } from "./api";
import { ConfidenceCheck } from "./ConfidenceCheck";

vi.mock("./api");

/**
 * The optional self-rating (PRG-06's eighth box).
 *
 * Confidence is only ever the candidate's own answer. The control says it
 * is optional and never used to judge them, saves the moment a choice is
 * made, can be changed, and on the way out shows both of the candidate's
 * answers side by side without computing anything from them.
 */

function renderCheck(
  phase: "before" | "after",
  confidence: SessionConfidence = {},
) {
  vi.mocked(api.getConfidence).mockResolvedValue(confidence);
  return render(<ConfidenceCheck sessionId="s-1" phase={phase} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.mocked(api.getConfidence).mockReset();
  vi.mocked(api.rateConfidence).mockReset();
});

describe("the confidence check", () => {
  it("asks before a session, and says it is optional and never judged", async () => {
    renderCheck("before");

    expect(
      await screen.findByRole("group", {
        name: "How confident do you feel going in?",
      }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "Optional. Only you see this, and it is never used to judge your answers.",
      ),
    ).toBeInTheDocument();
    expect(screen.getAllByRole("radio")).toHaveLength(5);
  });

  it("saves the moment a choice is made", async () => {
    const user = userEvent.setup();
    renderCheck("before");
    vi.mocked(api.rateConfidence).mockResolvedValue({
      before: { rating: 3, reported_at: "2026-12-03T09:00:00Z" },
    });

    await user.click(await screen.findByRole("radio", { name: "3" }));

    await waitFor(() =>
      expect(vi.mocked(api.rateConfidence)).toHaveBeenCalledWith(
        "s-1",
        "before",
        3,
      ),
    );
    expect(
      await screen.findByText("Saved. You can change it at any time."),
    ).toBeInTheDocument();
  });

  it("shows an earlier answer as chosen", async () => {
    renderCheck("before", {
      before: { rating: 2, reported_at: "2026-12-03T09:00:00Z" },
    });

    expect(await screen.findByRole("radio", { name: "2" })).toBeChecked();
  });

  it("asks again afterwards and shows both answers side by side", async () => {
    renderCheck("after", {
      before: { rating: 2, reported_at: "2026-12-03T09:00:00Z" },
      after: { rating: 4, reported_at: "2026-12-03T10:00:00Z" },
    });

    expect(
      await screen.findByRole("group", {
        name: "How confident do you feel now?",
      }),
    ).toBeInTheDocument();
    expect(screen.getByTestId("confidence-pair")).toHaveTextContent(
      "You said 2 before the session and 4 after.",
    );
    // Nothing is computed from the two: no difference, no trend.
    expect(document.body.textContent).not.toMatch(/\+2|improv|up by|rose/i);
  });

  it("says plainly when an answer could not be saved", async () => {
    const user = userEvent.setup();
    renderCheck("after");
    vi.mocked(api.rateConfidence).mockRejectedValue(new Error("offline"));

    await user.click(await screen.findByRole("radio", { name: "5" }));

    expect(
      await screen.findByText(
        "That answer was not saved. Choose again to retry.",
      ),
    ).toBeInTheDocument();
  });

  it(
    "stays out of the way when the ratings cannot be read",
    { timeout: 10_000 },
    async () => {
      vi.mocked(api.getConfidence).mockRejectedValue(new Error("offline"));
      const { container } = render(
        <ConfidenceCheck sessionId="s-1" phase="before" />,
        {
          wrapper: ({ children }: { children: ReactNode }) => (
            <QueryProvider>{children}</QueryProvider>
          ),
        },
      );

      // An optional question is not worth an error on the page that
      // matters; it simply is not asked.
      await waitFor(
        () => expect(vi.mocked(api.getConfidence)).toHaveBeenCalledTimes(3),
        { timeout: 8000 },
      );
      expect(container).toBeEmptyDOMElement();
    },
  );
});
