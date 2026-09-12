import { act, render, screen, waitFor, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import { ApiError } from "@/lib/api/client";
import * as api from "@/lib/auth/api";
import { QueryProvider } from "@/lib/api/QueryProvider";

import { OAuthCallback, SLOW_AFTER_MS } from "./OAuthCallback";

vi.mock("@/lib/auth/api");

/**
 * IAM-08's callback screen. What it must get right is the failure: this is the
 * one screen somebody reaches having already left the product, so a dead end
 * here is a person who cannot sign in and has nothing to read.
 *
 * What it must not do is lie while it waits. The stages it draws are the
 * prototype's, and each one is asserted to move on something that happened
 * rather than on the clock.
 */
function renderCallback(
  props: Partial<Parameters<typeof OAuthCallback>[0]> = {},
) {
  const onSignedIn = vi.fn();
  const view = render(
    <OAuthCallback
      provider="google"
      providerLabel="Google"
      state="the-state"
      code="the-code"
      providerError=""
      onSignedIn={onSignedIn}
      {...props}
    />,
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    },
  );
  return { onSignedIn, ...view };
}

/** The three stages, in the order the prototype lists them. */
function stages() {
  const [verify, match, load] = within(
    screen.getByRole("list", { name: /progress/i }),
  ).getAllByRole("listitem");
  return { verify, match, load };
}

afterEach(() => {
  vi.mocked(api.completeOAuth).mockReset();
  vi.useRealTimers();
});

describe("the OAuth callback", () => {
  it("completes the sign-in on arrival, without asking anything", async () => {
    vi.mocked(api.completeOAuth).mockResolvedValue({
      session: {} as never,
      redirect_to: "",
    });

    const { onSignedIn } = renderCallback();

    await waitFor(() =>
      expect(api.completeOAuth).toHaveBeenCalledWith(
        "google",
        "the-state",
        "the-code",
      ),
    );
    await waitFor(() => expect(onSignedIn).toHaveBeenCalledWith("/practice"));
    // Nothing to press: the provider has already redirected.
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("names the provider while it waits, with its mark in the ring", () => {
    vi.mocked(api.completeOAuth).mockReturnValue(new Promise(() => {}));

    const { container } = renderCallback();

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      /Completing sign-in with Google/,
    );
    // The G somebody pressed on the sign-in screen, so they can see they are
    // where they meant to be.
    expect(container.querySelector("[data-provider-mark] svg")).not.toBeNull();
  });

  /**
   * The fifth criterion. A refusal must name what happened and offer email and
   * password, rather than leaving somebody on a spinner they cannot escape.
   */
  it("offers email and password when the sign-in is refused", async () => {
    vi.mocked(api.completeOAuth).mockRejectedValue(
      new ApiError({
        status: 409,
        code: "OAUTH_STATE_EXPIRED",
        message: "That sign-in took too long. Start again and it will work.",
        requestId: "req_8Kd2Ln4Q",
      }),
    );

    renderCallback();

    expect(await screen.findByText(/took too long/)).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /back to sign in/i }),
    ).toHaveAttribute("href", "/login");
    // The reference, so somebody contacting us can quote it.
    expect(screen.getByText("req_8Kd2Ln4Q")).toBeInTheDocument();
  });

  /** Seen in a screenshot: "Reference ·" with nothing after it. */
  it("does not label a reference it does not have", async () => {
    vi.mocked(api.completeOAuth).mockRejectedValue(
      new ApiError({
        status: 500,
        code: "INTERNAL",
        message: "Something went wrong.",
        requestId: "",
      }),
    );

    renderCallback();

    expect(await screen.findByText(/Something went wrong/)).toBeInTheDocument();
    expect(screen.queryByText(/Reference/)).not.toBeInTheDocument();
  });

  /** A provider that declines redirects with an error and no code. */
  it("treats a provider's own refusal as a failure rather than a missing code", async () => {
    renderCallback({ providerError: "access_denied", code: "" });

    expect(
      await screen.findByText(/Google did not complete the sign-in/),
    ).toBeInTheDocument();
    expect(api.completeOAuth).not.toHaveBeenCalled();
  });

  /** A truncated or hand-typed callback link. */
  it("does not call the server when the provider sent nothing back", async () => {
    renderCallback({ state: "", code: "" });

    expect(
      await screen.findByRole("heading", {
        name: /could not finish that sign-in/i,
      }),
    ).toBeInTheDocument();
    expect(api.completeOAuth).not.toHaveBeenCalled();
  });

  /**
   * All three reasons are shown because none of them can be told apart from
   * outside: the server answers one refusal for a forged state and a replayed
   * one on purpose, so the screen must not claim to know which.
   */
  it("says why this usually happens without claiming to know which", async () => {
    renderCallback({ state: "", code: "" });

    expect(
      await screen.findByText(/started in one tab and finished in another/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/consent screen and the authorisation code expired/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/copied and opened somewhere else/),
    ).toBeInTheDocument();
  });

  it("has no accessibility violations while working", async () => {
    vi.mocked(api.completeOAuth).mockReturnValue(new Promise(() => {}));

    const { container } = renderCallback();

    expect(await axe(container)).toHaveNoViolations();
  });
});

/**
 * The stages are the prototype's three, and they are true. Each moves on a
 * thing that happened: the provider's redirect carrying what it should, the
 * server answering, the navigation starting. A stage that moved because a
 * timer fired would be an animation dressed as telemetry, on the screen where
 * somebody is waiting to learn whether they are signed in.
 */
describe("what the stages say", () => {
  it("has made the check it can make on arrival, and is waiting on the server", async () => {
    vi.mocked(api.completeOAuth).mockReturnValue(new Promise(() => {}));

    renderCallback();

    const { verify, match, load } = stages();
    expect(verify).toHaveTextContent(/Verifying the provider response/);
    expect(verify).toHaveTextContent(/Done/);
    await waitFor(() => expect(match).toHaveTextContent(/In progress/));
    expect(match).toHaveTextContent(/Matching your Prepeet account/);
    expect(match).toHaveAttribute("aria-current", "step");
    expect(load).toHaveTextContent(/Not started/);
    expect(screen.getByRole("status")).toHaveTextContent(
      /Matching your Prepeet account/,
    );
  });

  it("moves on when the server answers, and says how long it took", async () => {
    vi.mocked(api.completeOAuth).mockResolvedValue({
      session: {} as never,
      redirect_to: "/practice",
    });

    const { onSignedIn } = renderCallback();

    await waitFor(() => expect(onSignedIn).toHaveBeenCalled());
    const { match, load } = stages();
    expect(match).toHaveTextContent(/Done/);
    // A measured figure, not a scripted one.
    expect(match).toHaveTextContent(/(<0\.1|\d+\.\d)s/);
    expect(load).toHaveTextContent(/In progress/);
    expect(screen.getByRole("status")).toHaveTextContent(
      /Signed in\. Opening your workspace/,
    );
  });

  it("does not advance on the clock while the server has not answered", async () => {
    vi.useFakeTimers();
    vi.mocked(api.completeOAuth).mockReturnValue(new Promise(() => {}));

    renderCallback();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(SLOW_AFTER_MS * 5);
    });

    const { match, load } = stages();
    expect(match).not.toHaveTextContent(/Done/);
    expect(load).toHaveTextContent(/Not started/);
  });

  /** The prototype's slow state, entered on time passing rather than pretended. */
  it("says so after six seconds, and offers email instead", async () => {
    vi.useFakeTimers();
    vi.mocked(api.completeOAuth).mockReturnValue(new Promise(() => {}));

    renderCallback();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(SLOW_AFTER_MS + 1);
    });

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      /Still completing sign-in with Google/,
    );
    expect(
      screen.getByText("This is taking longer than usual."),
    ).toBeInTheDocument();
    const { match } = stages();
    expect(match).toHaveTextContent(/Taking longer/);
    expect(match).toHaveTextContent("6s+");
    expect(
      screen.getByRole("link", { name: /cancel and use email instead/i }),
    ).toHaveAttribute("href", "/login");
    // Still trying: a late answer is still an answer.
    expect(api.completeOAuth).toHaveBeenCalledTimes(1);
  });

  it("has no accessibility violations while slow", async () => {
    vi.useFakeTimers();
    vi.mocked(api.completeOAuth).mockReturnValue(new Promise(() => {}));

    const { container } = renderCallback();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(SLOW_AFTER_MS + 1);
    });
    vi.useRealTimers();

    expect(await axe(container)).toHaveNoViolations();
  });
});

/**
 * Regression from the IAM-08 review. The destination recorded when the sign-in
 * started was returned by the server and discarded twice over: the handler
 * assigned it to _, and this screen navigated to /practice unconditionally.
 * Somebody sent to sign in from a results page came back to the practice list.
 */
describe("where the callback sends somebody", () => {
  it("goes where the sign-in was started from", async () => {
    vi.mocked(api.completeOAuth).mockResolvedValue({
      session: {} as never,
      redirect_to: "/session/abc/results",
    });

    const { onSignedIn } = renderCallback();

    await waitFor(() =>
      expect(onSignedIn).toHaveBeenCalledWith("/session/abc/results"),
    );
  });

  /** No destination falls back rather than navigating to an empty string. */
  it("falls back to the practice list when there was none", async () => {
    vi.mocked(api.completeOAuth).mockResolvedValue({
      session: {} as never,
      redirect_to: "",
    });

    const { onSignedIn } = renderCallback();

    await waitFor(() => expect(onSignedIn).toHaveBeenCalledWith("/practice"));
  });
});
