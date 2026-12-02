import { render } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import * as api from "@/features/prepare/screeningApi";

vi.mock("@/features/prepare/screeningApi");

import ScreeningPreparePage from "./page";

/** The destination hands the session id in the path to the screen. */
describe("ScreeningPreparePage", () => {
  it("reads the session the path names", async () => {
    vi.mocked(api.getScreeningSession).mockReturnValue(new Promise(() => {}));
    const page = await ScreeningPreparePage({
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
