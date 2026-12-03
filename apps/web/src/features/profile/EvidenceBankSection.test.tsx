import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { QueryProvider } from "@/lib/api/QueryProvider";

import * as api from "./evidence";
import type { EvidenceExample } from "./evidence";
import { EvidenceBankSection } from "./EvidenceBankSection";

vi.mock("./evidence");

/**
 * The private evidence bank (PRO-05), ported from the profile prototype.
 *
 * What it has to get right: it says these are the candidate's notes and
 * not scores, and that no employer and no evaluation reads them; a
 * half-written example is a draft, kept and offered for finishing; and a
 * deletion says exactly what it changes, which is nothing but the example,
 * because progression never reads the bank.
 */

function example(overrides: Partial<EvidenceExample> = {}): EvidenceExample {
  return {
    id: "00000000-0000-7000-8000-0000000000f1",
    title: "Duplicate orders at Northgate",
    competency: "Debugging & incident response",
    situation: "1,400 jobs re-ran over a weekend.",
    task: "I was second on call.",
    action: "I stopped the scheduler and wrote a reversal script.",
    result: "Reversed 1,382 duplicates before Monday.",
    draft: false,
    created_at: "2026-08-10T09:00:00Z",
    updated_at: "2026-08-14T09:00:00Z",
    ...overrides,
  };
}

function renderSection(examples: EvidenceExample[] = []) {
  vi.mocked(api.listExamples).mockResolvedValue(examples);
  return render(<EvidenceBankSection />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

beforeEach(() => {
  vi.mocked(api.listCompetencies).mockResolvedValue([
    "Debugging & incident response",
    "Systems design",
  ]);
});

afterEach(() => {
  vi.mocked(api.listExamples).mockReset();
  vi.mocked(api.createExample).mockReset();
  vi.mocked(api.updateExample).mockReset();
  vi.mocked(api.deleteExample).mockReset();
  vi.mocked(api.listCompetencies).mockReset();
});

describe("the evidence bank", () => {
  it("says these are the candidate's notes, read by no employer and no evaluation", async () => {
    renderSection([example()]);

    expect(
      await screen.findByText(/notes you wrote, not scores we gave you/i),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/never sends them to an employer/i),
    ).toBeInTheDocument();
    expect(document.body.textContent).not.toContain("—");
  });

  it("lists each example with its competency and when it was updated", async () => {
    renderSection([example()]);

    const item = await screen.findByTestId(
      "example-00000000-0000-7000-8000-0000000000f1",
    );
    expect(
      within(item).getByText("Duplicate orders at Northgate"),
    ).toBeInTheDocument();
    expect(
      within(item).getByText("Debugging & incident response"),
    ).toBeInTheDocument();
    expect(within(item).getByText("Updated 14 August")).toBeInTheDocument();
    expect(
      within(item).getByText(
        "I stopped the scheduler and wrote a reversal script.",
      ),
    ).toBeInTheDocument();
  });

  it("keeps a half-written example as a draft and offers to finish it", async () => {
    renderSection([example({ action: "", result: "", draft: true })]);

    const item = await screen.findByTestId(
      "example-00000000-0000-7000-8000-0000000000f1",
    );
    expect(
      within(item).getByText("Draft · started 10 August"),
    ).toBeInTheDocument();
    expect(within(item).getAllByText("Not written up yet.")).toHaveLength(2);
    expect(
      within(item).getByRole("button", { name: "Finish this example" }),
    ).toBeInTheDocument();
  });

  it("writes a new example from the form", async () => {
    const user = userEvent.setup();
    renderSection();
    vi.mocked(api.createExample).mockResolvedValue(example());

    await user.click(
      await screen.findByRole("button", { name: "Add example" }),
    );
    await user.type(screen.getByLabelText("Short title"), "Pricing split");
    await user.selectOptions(
      await screen.findByLabelText("Competency this evidences"),
      "Systems design",
    );
    await user.type(
      screen.getByLabelText("Action"),
      "I wrote up both options.",
    );
    await user.click(screen.getByRole("button", { name: "Save example" }));

    await waitFor(() =>
      expect(vi.mocked(api.createExample)).toHaveBeenCalledWith({
        title: "Pricing split",
        competency: "Systems design",
        situation: "",
        task: "",
        action: "I wrote up both options.",
        result: "",
      }),
    );
    await waitFor(() =>
      expect(screen.queryByLabelText("Short title")).not.toBeInTheDocument(),
    );
  });

  it("edits an example in its own form, filled with what is there", async () => {
    const user = userEvent.setup();
    renderSection([example()]);
    vi.mocked(api.updateExample).mockResolvedValue(example());

    const item = await screen.findByTestId(
      "example-00000000-0000-7000-8000-0000000000f1",
    );
    await user.click(within(item).getByRole("button", { name: "Edit" }));
    const title = screen.getByLabelText("Short title");
    expect(title).toHaveValue("Duplicate orders at Northgate");
    await user.clear(title);
    await user.type(title, "Northgate duplicates");
    await user.click(screen.getByRole("button", { name: "Save example" }));

    await waitFor(() =>
      expect(vi.mocked(api.updateExample)).toHaveBeenCalledWith(
        "00000000-0000-7000-8000-0000000000f1",
        expect.objectContaining({ title: "Northgate duplicates" }),
      ),
    );
  });

  it("keeps what was typed and says why when a save is refused", async () => {
    const user = userEvent.setup();
    renderSection();
    vi.mocked(api.createExample).mockRejectedValue(
      new ApiError({
        status: 400,
        code: "VALIDATION_FAILED",
        message:
          "That example could not be saved: a title is at most 120 characters.",
      }),
    );

    await user.click(
      await screen.findByRole("button", { name: "Add example" }),
    );
    await user.type(screen.getByLabelText("Short title"), "Pricing split");
    await user.click(screen.getByRole("button", { name: "Save example" }));

    expect(
      await screen.findByText(
        "That example could not be saved: a title is at most 120 characters.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Short title")).toHaveValue("Pricing split");
  });

  it("says nothing typed is lost when a save fails for another reason", async () => {
    const user = userEvent.setup();
    renderSection();
    vi.mocked(api.createExample).mockRejectedValue(new Error("offline"));

    await user.click(
      await screen.findByRole("button", { name: "Add example" }),
    );
    await user.type(screen.getByLabelText("Short title"), "Pricing split");
    await user.click(screen.getByRole("button", { name: "Save example" }));

    expect(
      await screen.findByText(
        "That example was not saved. Nothing you typed is lost; try again.",
      ),
    ).toBeInTheDocument();
  });

  it("closes the form without saving on cancel", async () => {
    const user = userEvent.setup();
    renderSection();

    await user.click(
      await screen.findByRole("button", { name: "Add example" }),
    );
    await user.click(screen.getByRole("button", { name: "Cancel" }));

    expect(screen.queryByLabelText("Short title")).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add example" }),
    ).toBeInTheDocument();
    expect(vi.mocked(api.createExample)).not.toHaveBeenCalled();
  });

  it("keeps a competency the catalogue no longer names", async () => {
    // The example's own label survives the catalogue changing under it.
    const user = userEvent.setup();
    renderSection([example({ competency: "Pricing strategy" })]);

    const item = await screen.findByTestId(
      "example-00000000-0000-7000-8000-0000000000f1",
    );
    await user.click(within(item).getByRole("button", { name: "Edit" }));

    expect(
      await screen.findByLabelText("Competency this evidences"),
    ).toHaveValue("Pricing strategy");
  });

  it("does not send an example with no title", async () => {
    const user = userEvent.setup();
    renderSection();

    await user.click(
      await screen.findByRole("button", { name: "Add example" }),
    );
    await user.click(screen.getByRole("button", { name: "Save example" }));

    expect(vi.mocked(api.createExample)).not.toHaveBeenCalled();
  });

  it("says a deletion changes nothing else before it deletes", async () => {
    const user = userEvent.setup();
    renderSection([example()]);
    vi.mocked(api.deleteExample).mockResolvedValue(undefined);

    const item = await screen.findByTestId(
      "example-00000000-0000-7000-8000-0000000000f1",
    );
    await user.click(within(item).getByRole("button", { name: "Delete" }));
    expect(vi.mocked(api.deleteExample)).not.toHaveBeenCalled();
    expect(
      within(item).getByText(
        "Deleting removes this example and nothing else. Your results, readiness, goals and progress stay exactly as they are, because none of them reads your evidence bank.",
      ),
    ).toBeInTheDocument();

    await user.click(
      within(item).getByRole("button", { name: "Delete this example" }),
    );
    await waitFor(() =>
      expect(vi.mocked(api.deleteExample)).toHaveBeenCalledWith(
        "00000000-0000-7000-8000-0000000000f1",
      ),
    );
  });

  it("can step back from a deletion", async () => {
    const user = userEvent.setup();
    renderSection([example()]);

    const item = await screen.findByTestId(
      "example-00000000-0000-7000-8000-0000000000f1",
    );
    await user.click(within(item).getByRole("button", { name: "Delete" }));
    await user.click(within(item).getByRole("button", { name: "Keep it" }));
    expect(
      within(item).queryByRole("button", { name: "Delete this example" }),
    ).not.toBeInTheDocument();
    expect(vi.mocked(api.deleteExample)).not.toHaveBeenCalled();
  });

  it("invites a first example rather than showing an empty list", async () => {
    renderSection();

    expect(
      await screen.findByText(
        "No examples yet. Write up one you would like to be able to tell well.",
      ),
    ).toBeInTheDocument();
  });

  it(
    "says the examples are unchanged when they cannot be loaded",
    { timeout: 10_000 },
    async () => {
      vi.mocked(api.listExamples).mockRejectedValue(new Error("offline"));
      render(<EvidenceBankSection />, {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryProvider>{children}</QueryProvider>
        ),
      });

      expect(
        await screen.findByText(
          "Your examples could not be loaded. They are stored and unchanged; only this view failed.",
          undefined,
          { timeout: 8000 },
        ),
      ).toBeInTheDocument();
    },
  );
});
