import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import * as auth from "@/lib/auth/api";

import { NameSection } from "./NameSection";

vi.mock("@/lib/auth/api");

const refresh = vi.fn(async () => {});
let user: { firstName?: string; lastName?: string } | null = null;

vi.mock("@/lib/auth/session", () => ({
  useSession: () => ({
    status: "signed-in",
    user,
    can: () => false,
    refresh,
  }),
}));

/**
 * The one place somebody changes what the product calls them.
 *
 * What is worth guarding: that both halves go together, so clearing one is
 * not mistaken for leaving it alone; that the stored answer replaces what was
 * typed, because the server's is the normalised one; that the session is
 * re-read rather than patched, so the shell and the greeting agree with the
 * form; and that a name the server would refuse is never sent.
 */

function renderSection() {
  return render(<NameSection />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.mocked(auth.saveName).mockReset();
  refresh.mockClear();
  user = null;
});

describe("NameSection", () => {
  it("starts from the name the session already holds", () => {
    user = { firstName: "Ada", lastName: "Lovelace" };
    renderSection();

    expect(screen.getByTestId("first-name")).toHaveValue("Ada");
    expect(screen.getByTestId("last-name")).toHaveValue("Lovelace");
  });

  it("sends both halves, shows what was stored and re-reads the session", async () => {
    user = { firstName: "Ada", lastName: "Lovelace" };
    vi.mocked(auth.saveName).mockResolvedValue({
      first_name: "Ada",
      last_name: "",
    });
    renderSection();

    // Clearing the surname is an answer, and it has to reach the server as
    // one rather than as an absent field.
    await userEvent.clear(screen.getByTestId("last-name"));
    await userEvent.type(screen.getByTestId("first-name"), " ");
    await userEvent.click(
      screen.getByRole("button", { name: "Save your name" }),
    );

    expect(await screen.findByRole("status")).toHaveTextContent("Saved.");
    expect(auth.saveName).toHaveBeenCalledWith({
      first_name: "Ada ",
      last_name: "",
    });
    // The server trims; the form shows its answer, not the keystrokes.
    expect(screen.getByTestId("first-name")).toHaveValue("Ada");
    expect(refresh).toHaveBeenCalledOnce();
  });

  it("withdraws the saved note as soon as the name is edited again", async () => {
    vi.mocked(auth.saveName).mockResolvedValue({
      first_name: "Ada",
      last_name: "",
    });
    renderSection();

    await userEvent.type(screen.getByTestId("first-name"), "Ada");
    await userEvent.click(
      screen.getByRole("button", { name: "Save your name" }),
    );
    expect(await screen.findByRole("status")).toBeInTheDocument();

    await userEvent.type(screen.getByTestId("last-name"), "L");
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });

  it("refuses a name longer than the server stores, without sending it", async () => {
    renderSection();

    await userEvent.type(screen.getByTestId("first-name"), "a".repeat(81));

    expect(screen.getByRole("alert")).toHaveTextContent(
      "A name cannot be longer than 80 characters.",
    );
    expect(
      screen.getByRole("button", { name: "Save your name" }),
    ).toBeDisabled();
    expect(auth.saveName).not.toHaveBeenCalled();
  });

  it("says the name is unchanged when the save fails", async () => {
    vi.mocked(auth.saveName).mockRejectedValue(new Error("down"));
    renderSection();

    await userEvent.type(screen.getByTestId("first-name"), "Ada");
    await userEvent.click(
      screen.getByRole("button", { name: "Save your name" }),
    );

    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(
        "That could not be saved. Your name is unchanged.",
      ),
    );
    expect(refresh).not.toHaveBeenCalled();
  });
});
