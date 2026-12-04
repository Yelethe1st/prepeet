import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import * as api from "@/features/privacy/api";

vi.mock("@/features/privacy/api");

import DataRequestsPage from "./page";

/** The destination renders the screen, which reads the caller's requests. */
describe("DataRequestsPage", () => {
  it("reads the caller's requests", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([]);
    render(<DataRequestsPage />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });
    expect(
      await screen.findByRole("heading", { level: 1, name: /your data/i }),
    ).toBeInTheDocument();
    expect(api.listDataRequests).toHaveBeenCalled();
  });

  it("also offers the improvement consents for withdrawal (SEC-04)", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([]);
    vi.mocked(api.listImprovementConsents).mockResolvedValue([]);
    render(<DataRequestsPage />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });
    expect(
      await screen.findByText(/improving prepeet with your practice/i),
    ).toBeInTheDocument();
  });
});
