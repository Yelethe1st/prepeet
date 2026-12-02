import { render } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import * as api from "@/features/screening/api";

vi.mock("@/features/screening/api");

import ScreeningReceiptPage from "./page";

/** The receipt destination reads the session the path names. */
describe("ScreeningReceiptPage", () => {
  it("reads the session the path names", async () => {
    vi.mocked(api.getScreeningSession).mockReturnValue(new Promise(() => {}));
    const page = await ScreeningReceiptPage({
      params: Promise.resolve({ id: "ses-1" }),
    });
    render(page, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });
    expect(api.getScreeningSession).toHaveBeenCalledWith("ses-1");
  });
});
