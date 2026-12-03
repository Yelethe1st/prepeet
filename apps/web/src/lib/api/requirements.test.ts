import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "./client";
import {
  listRequirementMetrics,
  createRequirement,
  eraseRequirement,
  listRequirements,
  reviseRequirement,
  setRequirementStatus,
} from "./requirements";

vi.mock("./client", () => ({ apiFetch: vi.fn() }));

/**
 * The personal requirement calls.
 *
 * Addresses and verbs, for the reason the goals calls are tested: every
 * screen test mocks this module, so a wrong path is a defect nothing else
 * catches. The verbs carry meaning here. A revision is a PUT because it
 * replaces the intent with a new version; a status change is a PATCH; and
 * erasure is a DELETE, which is distinct from retiring.
 */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("the personal requirement calls", () => {
  it("lists the caller's requirements and unwraps them", async () => {
    const requirements = [{ id: "r-1" }];
    vi.mocked(apiFetch).mockResolvedValue({ requirements } as never);

    await expect(listRequirements()).resolves.toBe(requirements);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/requirements");
  });

  it("posts an intent and answers what it resolved to", async () => {
    const created = { id: "r-2" };
    vi.mocked(apiFetch).mockResolvedValue(created as never);

    await expect(createRequirement("greet the interviewer")).resolves.toBe(
      created,
    );
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/requirements", {
      method: "POST",
      body: { intent: "greet the interviewer" },
    });
  });

  it("revises with PUT, as a new version", async () => {
    vi.mocked(apiFetch).mockResolvedValue({ id: "r-1" } as never);

    await reviseRequirement("r-1", "ask a question");

    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/requirements/r-1", {
      method: "PUT",
      body: { intent: "ask a question" },
    });
  });

  it("changes a status with PATCH", async () => {
    vi.mocked(apiFetch).mockResolvedValue(undefined as never);

    await setRequirementStatus("r-1", "active");

    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/requirements/r-1", {
      method: "PATCH",
      body: { status: "active" },
    });
  });

  it("erases with DELETE, which is not retiring", async () => {
    vi.mocked(apiFetch).mockResolvedValue(undefined as never);

    await eraseRequirement("r-1");

    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/requirements/r-1", {
      method: "DELETE",
    });
  });
});

describe("the requirement metrics call", () => {
  it("reads the caller's metrics and unwraps them", async () => {
    const metrics = [{ requirement_id: "r-1" }];
    vi.mocked(apiFetch).mockResolvedValue({ metrics } as never);

    await expect(listRequirementMetrics()).resolves.toBe(metrics);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith(
      "/me/practice/requirement-metrics",
    );
  });
});
