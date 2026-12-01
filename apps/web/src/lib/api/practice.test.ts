import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "./client";
import {
  getPracticeHistory,
  getPracticeSuggestions,
  setPersonalisation,
} from "./practice";

vi.mock("./client", () => ({ apiFetch: vi.fn() }));

/**
 * The practice history calls.
 *
 * Addresses and verbs, because every screen test mocks this module and a
 * wrong path is a defect nothing else would catch.
 */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("the practice history calls", () => {
  it("reads the suggestions", async () => {
    const suggestions = { personalisation_enabled: true, requirements: [] };
    vi.mocked(apiFetch).mockResolvedValue(suggestions as never);

    await expect(getPracticeSuggestions()).resolves.toBe(suggestions);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith(
      "/me/practice/suggestions",
    );
  });

  it("puts the switch and answers where it now stands", async () => {
    vi.mocked(apiFetch).mockResolvedValue({ enabled: false } as never);

    await expect(setPersonalisation(false)).resolves.toBe(false);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith(
      "/me/practice/personalisation",
      { method: "PUT", body: { enabled: false } },
    );
  });

  it("reads the whole history", async () => {
    const history = { requirements: [] };
    vi.mocked(apiFetch).mockResolvedValue(history as never);

    await expect(getPracticeHistory()).resolves.toBe(history);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/practice/history");
  });
});
