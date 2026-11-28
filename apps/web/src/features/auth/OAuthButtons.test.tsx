import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { act } from "react";
import { hydrateRoot } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import * as api from "@/lib/auth/api";
import { QueryProvider } from "@/lib/api/QueryProvider";

import { OAuthButtons } from "./OAuthButtons";

vi.mock("@/lib/auth/api");

function renderButtons() {
  return render(<OAuthButtons />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

beforeEach(() => {
  vi.stubGlobal("location", { assign: vi.fn() });
});

afterEach(() => {
  vi.mocked(api.listOAuthProviders).mockReset();
  vi.mocked(api.startOAuth).mockReset();
  vi.unstubAllGlobals();
  // The answer is remembered across visits now, and jsdom keeps one storage
  // for the whole file: without this, the first test to write one decides
  // what every later test sees before its own mock is consulted.
  localStorage.clear();
});

describe("the sign-in provider buttons", () => {
  it("draws one button per configured provider", async () => {
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [
        { id: "google", label: "Google" },
        { id: "microsoft", label: "Microsoft" },
      ],
    });

    renderButtons();

    expect(
      await screen.findByRole("button", { name: /Continue with Google/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Continue with Microsoft/ }),
    ).toBeInTheDocument();
  });

  /**
   * IAM-08's sixth criterion, from the other side: a deployment with none
   * configured shows email and password alone, not an empty heading or a
   * divider with nothing above it.
   */
  it("renders nothing at all when no provider is configured", async () => {
    vi.mocked(api.listOAuthProviders).mockResolvedValue({ providers: [] });

    const { container } = renderButtons();

    // Waits for the empty container rather than for the call. The component
    // draws placeholders while it asks, so "has been called" is no longer the
    // moment the answer is known; the guarantee is what is left afterwards.
    await waitFor(() => expect(container).toBeEmptyDOMElement());
    expect(
      screen.queryByText(/or sign in with email/i),
    ).not.toBeInTheDocument();
  });

  it("sends the browser where the server said", async () => {
    const user = userEvent.setup();
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [{ id: "google", label: "Google" }],
    });
    vi.mocked(api.startOAuth).mockResolvedValue({
      authorization_url: "https://accounts.google.example/authorize?state=abc",
      state: "abc",
    });

    renderButtons();
    await user.click(
      await screen.findByRole("button", { name: /Continue with Google/ }),
    );

    await waitFor(() =>
      expect(window.location.assign).toHaveBeenCalledWith(
        "https://accounts.google.example/authorize?state=abc",
      ),
    );
  });

  /**
   * A provider that cannot be reached must not take the screen over: the form
   * beneath still works, so this says what failed and points at it.
   */
  it("keeps the form usable when a provider cannot be reached", async () => {
    const user = userEvent.setup();
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [{ id: "google", label: "Google" }],
    });
    vi.mocked(api.startOAuth).mockRejectedValue(new Error("offline"));

    renderButtons();
    await user.click(
      await screen.findByRole("button", { name: /Continue with Google/ }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /email and password/i,
    );
    expect(
      screen.getByRole("button", { name: /Continue with Google/ }),
    ).toBeEnabled();
  });
});

describe("the provider buttons as the prototype draws them", () => {
  it("gives each provider its own logo", async () => {
    // The prototype draws a letter badge in the provider's colours, which is a
    // placeholder standing where the one thing on the button people actually
    // recognise belongs: nobody reads "Continue with Google", they look for
    // the G. Decorative either way, so it stays hidden from assistive
    // technology: the button already says the provider's name, and a screen
    // reader announcing the logo too is worse rather than more informative.
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [
        { id: "google", label: "Google" },
        { id: "microsoft", label: "Microsoft" },
      ],
    });

    renderButtons();

    const google = await screen.findByRole("button", {
      name: "Continue with Google",
    });
    const mark = google.querySelector("[data-provider-mark]");
    expect(mark).not.toBeNull();
    expect(mark).toHaveAttribute("aria-hidden", "true");
    // The real mark, not a letter standing in for it.
    expect(mark?.querySelector("svg")).not.toBeNull();
    expect(mark).not.toHaveTextContent("G");

    const microsoft = await screen.findByRole("button", {
      name: "Continue with Microsoft",
    });
    expect(microsoft.querySelector("[data-provider-mark] svg")).not.toBeNull();
  });

  it("draws its logos inline, because the page may not fetch one", async () => {
    // The content policy admits no external images, so a logo fetched from
    // anywhere would silently render nothing. It would also be a network
    // request on the one screen that is trying not to wait for any.
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [{ id: "google", label: "Google" }],
    });

    renderButtons();

    const mark = (
      await screen.findByRole("button", { name: "Continue with Google" })
    ).querySelector("[data-provider-mark]");

    expect(mark?.querySelector("img")).toBeNull();
    expect(mark?.innerHTML).not.toContain("url(");
  });

  it("marks an unknown provider with its own initial", async () => {
    // A deployment may configure a provider this build has never heard of.
    // Falling back to the first letter of its label is better than no mark and
    // far better than a hardcoded list that silently omits it.
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [{ id: "okta", label: "Okta (Northwind Health)" }],
    });

    renderButtons();

    const button = await screen.findByRole("button", {
      name: /Continue with Okta/,
    });
    expect(button.querySelector("[data-provider-mark]")).toHaveTextContent("O");
  });

  it("shows placeholders while the list is loading", async () => {
    // The prototype draws skeletons rather than nothing. A row of buttons that
    // appears a beat after somebody has already started typing their password
    // moves the form under their hands, and a person who never saw the options
    // cannot know they were offered.
    vi.mocked(api.listOAuthProviders).mockImplementation(
      () => new Promise(() => {}),
    );

    renderButtons();

    expect(
      await screen.findByText(/checking which sign-in options are available/i),
    ).toBeInTheDocument();
  });

  it("says nothing at all once it knows there are none", async () => {
    // The placeholders are a promise that something is coming. Leaving them up
    // when the answer is "none" would be a lie told in skeleton form.
    vi.mocked(api.listOAuthProviders).mockResolvedValue({ providers: [] });

    const { container } = renderButtons();

    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });
});

describe("when the provider list will not load", () => {
  it("stops showing placeholders once the first attempt has failed", async () => {
    // react-query retries, so "still pending" is true long after the first
    // failure. A person whose API is unreachable would otherwise watch
    // skeleton buttons for as long as they cared to look, and the form
    // beneath works perfectly.
    vi.mocked(api.listOAuthProviders).mockRejectedValue(new Error("offline"));

    const { container } = renderButtons();

    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });
});

/**
 * The visit after the first one.
 *
 * The buttons are the first thing on this screen and were the last to arrive:
 * the request could not start until the page had hydrated, so every single
 * visit drew placeholders and then buttons. The answer is the same for
 * everybody and changes when a deployment changes, so the only reason to wait
 * for it was that nothing kept it.
 */
describe("the provider buttons, remembered", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("draws the buttons with no loading state when it has seen them before", async () => {
    localStorage.setItem(
      "prepeet.oauth-providers",
      JSON.stringify({
        answer: { providers: [{ id: "google", label: "Google" }] },
        at: Date.now(),
      }),
    );
    vi.mocked(api.listOAuthProviders).mockReturnValue(new Promise(() => {}));

    renderButtons();

    // Synchronously, without awaiting anything: this is the first paint, and
    // the request above never resolves.
    expect(
      screen.getByRole("button", { name: "Continue with Google" }),
    ).toBeInTheDocument();
    expect(screen.queryByText(/checking which sign-in options/i)).toBeNull();
  });

  it("hydrates the server loading state before reading remembered buttons", async () => {
    localStorage.setItem(
      "prepeet.oauth-providers",
      JSON.stringify({
        answer: { providers: [{ id: "google", label: "Google" }] },
        at: Date.now(),
      }),
    );
    vi.mocked(api.listOAuthProviders).mockReturnValue(new Promise(() => {}));

    const tree = (
      <QueryProvider>
        <OAuthButtons />
      </QueryProvider>
    );
    const serverHtml = renderToString(tree);
    expect(serverHtml).toContain('aria-busy="true"');

    const container = document.createElement("div");
    container.innerHTML = serverHtml;
    document.body.append(container);
    const consoleError = vi
      .spyOn(console, "error")
      .mockImplementation(() => undefined);

    let root: ReturnType<typeof hydrateRoot> | undefined;
    await act(async () => {
      root = hydrateRoot(container, tree);
    });

    expect(
      consoleError.mock.calls.some((call) =>
        String(call[0]).includes("Hydration failed"),
      ),
    ).toBe(false);
    expect(
      screen.getByRole("button", { name: "Continue with Google" }),
    ).toBeInTheDocument();

    await act(async () => root?.unmount());
    container.remove();
    consoleError.mockRestore();
  });

  it("remembers what it was told, for next time", async () => {
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [{ id: "google", label: "Google" }],
    });

    renderButtons();
    await screen.findByRole("button", { name: "Continue with Google" });

    expect(localStorage.getItem("prepeet.oauth-providers")).toContain("google");
  });

  it("asks again rather than trusting an answer older than the stale time", async () => {
    // Six minutes on a five-minute staleness. The remembered answer still
    // paints first, which is the point, and is corrected by the request that
    // starts immediately behind it.
    localStorage.setItem(
      "prepeet.oauth-providers",
      JSON.stringify({
        answer: { providers: [{ id: "google", label: "Google" }] },
        at: Date.now() - 6 * 60 * 1000,
      }),
    );
    vi.mocked(api.listOAuthProviders).mockResolvedValue({ providers: [] });

    renderButtons();

    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Continue with Google" }),
      ).toBeNull(),
    );
  });

  it("waits once rather than breaking when storage is unavailable", async () => {
    // Private windows and blocked site data genuinely throw.
    const original = localStorage.getItem;
    localStorage.getItem = () => {
      throw new Error("blocked");
    };
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [{ id: "google", label: "Google" }],
    });

    renderButtons();

    expect(
      await screen.findByRole("button", { name: "Continue with Google" }),
    ).toBeInTheDocument();
    localStorage.getItem = original;
  });

  it("ignores a remembered answer it cannot make sense of", async () => {
    localStorage.setItem("prepeet.oauth-providers", "{not json");
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [{ id: "google", label: "Google" }],
    });

    renderButtons();

    expect(
      await screen.findByRole("button", { name: "Continue with Google" }),
    ).toBeInTheDocument();
  });
});
