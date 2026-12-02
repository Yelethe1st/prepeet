import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import * as api from "@/features/screening/api";

let search = new URLSearchParams();
vi.mock("next/navigation", () => ({
  useSearchParams: () => search,
  useRouter: () => ({ push: vi.fn() }),
}));
vi.mock("@/features/screening/api");

import ScreeningAcceptPage from "./page";

/** The email's landing: the token is read from the link and resolved. */

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryProvider>{children}</QueryProvider>
);

beforeEach(() => {
  vi.resetAllMocks();
  search = new URLSearchParams();
});

describe("ScreeningAcceptPage", () => {
  it("resolves the token the email carried", async () => {
    search = new URLSearchParams("token=inv_abc");
    vi.mocked(api.resolveInvitation).mockResolvedValue({
      status: "expired",
      employer: "Acme",
    });
    render(<ScreeningAcceptPage />, { wrapper });

    expect(
      await screen.findByRole("heading", { name: /expired/i }),
    ).toBeInTheDocument();
    expect(api.resolveInvitation).toHaveBeenCalledWith("inv_abc");
  });

  it("treats a link without a token as invalid", () => {
    render(<ScreeningAcceptPage />, { wrapper });
    expect(
      screen.getByRole("heading", { name: /not valid/i }),
    ).toBeInTheDocument();
  });
});
