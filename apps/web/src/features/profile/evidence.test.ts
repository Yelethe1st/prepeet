import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "@/lib/api/client";

import {
  createExample,
  deleteExample,
  listCompetencies,
  listExamples,
  updateExample,
} from "./evidence";

vi.mock("@/lib/api/client", () => ({ apiFetch: vi.fn() }));

/**
 * The evidence bank's calls: the address and the verb for each, and the
 * competency list the form offers, which is every competency the catalogue
 * names, once each, in a stable order.
 */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

const draft = { title: "Duplicate orders", situation: "It broke." };

describe("the evidence bank calls", () => {
  it("lists the caller's examples", async () => {
    const examples = [{ id: "e-1" }];
    vi.mocked(apiFetch).mockResolvedValue({ examples } as never);

    await expect(listExamples()).resolves.toBe(examples);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/evidence-bank");
  });

  it("posts a new example", async () => {
    vi.mocked(apiFetch).mockResolvedValue({ id: "e-1" } as never);

    await createExample(draft);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/evidence-bank", {
      method: "POST",
      body: draft,
    });
  });

  it("puts a rewrite to the example's own address", async () => {
    vi.mocked(apiFetch).mockResolvedValue({ id: "e-1" } as never);

    await updateExample("e-1", draft);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/evidence-bank/e-1", {
      method: "PUT",
      body: draft,
    });
  });

  it("deletes by the example's own address", async () => {
    vi.mocked(apiFetch).mockResolvedValue(undefined as never);

    await deleteExample("e-1");
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/evidence-bank/e-1", {
      method: "DELETE",
    });
  });

  it("offers each catalogue competency once, in alphabetical order", async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      roles: [
        { competencies: ["Systems design", "Collaboration"] },
        { competencies: ["Collaboration", "Clinical reasoning"] },
      ],
    } as never);

    await expect(listCompetencies()).resolves.toEqual([
      "Clinical reasoning",
      "Collaboration",
      "Systems design",
    ]);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/catalog/roles");
  });
});
