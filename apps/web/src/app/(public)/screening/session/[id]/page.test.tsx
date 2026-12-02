import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

const LiveScreen = vi.fn<(props: unknown) => null>(() => null);
vi.mock("@/features/live/LiveScreen", () => ({
  LiveScreen: (props: unknown) => LiveScreen(props),
  screeningLive: { marker: "screening" },
}));

import ScreeningLivePage from "./page";

/** The live destination hands the session to the room on screening's routes. */
describe("ScreeningLivePage", () => {
  it("opens the room on the screening routes for the session in the path", async () => {
    render(
      await ScreeningLivePage({ params: Promise.resolve({ id: "ses-s" }) }),
    );
    expect(LiveScreen).toHaveBeenCalledWith(
      expect.objectContaining({
        sessionId: "ses-s",
        routes: { marker: "screening" },
      }),
    );
  });
});
