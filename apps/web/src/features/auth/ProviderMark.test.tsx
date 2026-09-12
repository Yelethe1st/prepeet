import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { ProviderMark } from "./ProviderMark";

/**
 * The mark two screens share: the button that starts a sign-in and the emblem
 * on the screen that finishes it. What matters is that a known provider gets
 * its real logo, an unknown one still gets something, and neither is read out.
 */
describe("a provider's mark", () => {
  it("draws Google's and Microsoft's own marks rather than a letter", () => {
    const { container } = render(
      <>
        <ProviderMark provider={{ id: "google", label: "Google" }} />
        <ProviderMark provider={{ id: "microsoft", label: "Microsoft" }} />
      </>,
    );

    const marks = container.querySelectorAll("[data-provider-mark]");
    expect(marks).toHaveLength(2);
    for (const mark of marks) {
      expect(mark.querySelector("svg")).not.toBeNull();
      expect(mark).not.toHaveTextContent(/./);
    }
  });

  /** Inline, because the CSP admits no external images. */
  it("never fetches the logo", () => {
    const { container } = render(
      <ProviderMark provider={{ id: "google", label: "Google" }} />,
    );

    expect(container.querySelector("img")).toBeNull();
  });

  /**
   * A provider this build has never heard of is still drawn from the server's
   * list; a hardcoded set that dropped it would be the opposite of that.
   */
  it("falls back to the first letter for a provider it does not know", () => {
    const { container } = render(
      <ProviderMark provider={{ id: "okta", label: "okta (Northwind)" }} />,
    );

    const mark = container.querySelector("[data-provider-mark]");
    expect(mark).toHaveTextContent("O");
    expect(mark?.querySelector("svg")).toBeNull();
  });

  /** The text beside it already names the provider. */
  it("is hidden from assistive technology at either size", () => {
    const { container } = render(
      <>
        <ProviderMark provider={{ id: "google", label: "Google" }} />
        <ProviderMark provider={{ id: "google", label: "Google" }} size="lg" />
      </>,
    );

    for (const mark of container.querySelectorAll("[data-provider-mark]")) {
      expect(mark).toHaveAttribute("aria-hidden", "true");
    }
  });
});
