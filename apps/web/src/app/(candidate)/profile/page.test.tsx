import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { SessionProvider } from "@/lib/auth/session";

import ProfilePage from "./page";
import * as api from "@/features/profile/api";

vi.mock("@/features/profile/api");
vi.mock("@/features/profile/EvidenceBankSection", () => ({
  EvidenceBankSection: () => <p>the evidence bank</p>,
}));

/**
 * The profile destination: the page owns the heading and the promise; the CV
 * section under it is CvSection's own suite's subject.
 */
describe("ProfilePage", () => {
  function renderPage(): void {
    vi.mocked(api.listDocuments).mockReturnValue(new Promise(() => {}));
    // The session too: the name section reads it, because the name is on the
    // identity rather than on the candidate profile.
    render(<ProfilePage />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>
          <SessionProvider>{children}</SessionProvider>
        </QueryProvider>
      ),
    });
  }

  it("has exactly one first-level heading", () => {
    renderPage();

    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
  });

  it("says extraction is assistive, never authoritative", () => {
    renderPage();

    // The stance PRO-04 exists to keep visible: the parsing proposes and the
    // person decides. The line most likely to be dropped in a redesign.
    expect(screen.getByText(/you decide/i)).toBeInTheDocument();
  });

  it("holds the evidence bank at the anchor the prototype links to", () => {
    renderPage();

    const heading = screen.getByRole("heading", { name: "Evidence bank" });
    expect(heading.closest("section")).toHaveAttribute("id", "evidence-bank");
    expect(screen.getByText("the evidence bank")).toBeInTheDocument();
  });
});
