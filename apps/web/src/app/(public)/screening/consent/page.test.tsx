import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import * as api from "@/features/screening/api";

let search = new URLSearchParams();
vi.mock("next/navigation", () => ({
  useSearchParams: () => search,
}));
vi.mock("@/features/screening/api");

import ScreeningConsentPage from "./page";

/** The consent step: the campaign is read from the link the accept built. */

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryProvider>{children}</QueryProvider>
);

beforeEach(() => {
  vi.resetAllMocks();
  search = new URLSearchParams();
});

describe("ScreeningConsentPage", () => {
  it("reads the disclosure for the campaign in the link", async () => {
    search = new URLSearchParams("campaign=cmp-1");
    vi.mocked(api.fetchDisclosure).mockReturnValue(new Promise(() => {}));
    render(<ScreeningConsentPage />, { wrapper });
    expect(api.fetchDisclosure).toHaveBeenCalledWith("cmp-1");
  });

  it("says what is missing when the link names no campaign", () => {
    render(<ScreeningConsentPage />, { wrapper });
    expect(screen.getByRole("alert")).toHaveTextContent(/invitation email/i);
    expect(api.fetchDisclosure).not.toHaveBeenCalled();
  });
});
