import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";

import { DataRequestsScreen } from "./DataRequestsScreen";
import * as api from "./api";

vi.mock("./api");

/**
 * SEC-07's surface. A person asks for a copy, a correction or deletion, and
 * sees for each request its state, its owner and when it is due, the privacy
 * team's progress in plain words, what could not be done and why, and once
 * answered, evidence they can keep.
 */

const owner = "Prepeet privacy and data governance";

const answered: api.DataRequest = {
  id: "00000000-0000-7000-8000-0000000000d2",
  kind: "export",
  state: "partly_completed",
  owner,
  received_at: "2026-11-02T10:00:00Z",
  due_at: "2026-12-02T10:00:00Z",
  events: [
    {
      state: "in_progress",
      note: "We have started collecting your data.",
      recorded_at: "2026-11-03T09:00:00Z",
    },
    {
      state: "partly_completed",
      note: "Your export was sent. Northwind Health's hiring record is kept for the period their policy requires.",
      evidence: "Export delivered 2026-11-20, reference EXP-1042",
      recorded_at: "2026-11-20T09:00:00Z",
    },
  ],
};

function renderScreen() {
  return render(<DataRequestsScreen />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.resetAllMocks();
});

const exported: api.DataRequest = {
  id: "00000000-0000-7000-8000-0000000000e1",
  kind: "export",
  state: "completed",
  owner,
  received_at: "2026-12-03T10:00:00Z",
  due_at: "2027-01-02T10:00:00Z",
  events: [],
  export: {
    digest: `sha256:${"e".repeat(64)}`,
    byte_size: 4096,
    created_at: "2026-12-03T10:00:00Z",
    expires_at: "2099-12-10T10:00:00Z",
    purged: false,
  },
};

describe("DataRequestsScreen", () => {
  it("shows each request's state, owner, deadline, progress and evidence", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([answered]);
    renderScreen();

    const request = await screen.findByRole("article", {
      name: /copy of your data/i,
    });
    // On the badge and on the step that set it.
    expect(within(request).getAllByText(/partly done/i)).toHaveLength(2);
    expect(within(request).getByText(owner)).toBeInTheDocument();
    expect(within(request).getByText(/2 december 2026/i)).toBeInTheDocument();
    expect(
      within(request).getByText(/hiring record is kept/i),
    ).toBeInTheDocument();
    expect(within(request).getByText(/EXP-1042/)).toBeInTheDocument();
  });

  it("says so when there are no requests yet", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([]);
    renderScreen();
    expect(
      await screen.findByText(/you have not made any requests/i),
    ).toBeInTheDocument();
  });

  it("files a copy request with no words and shows it at once", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([]);
    vi.mocked(api.fileDataRequest).mockResolvedValue({
      id: "00000000-0000-7000-8000-0000000000d3",
      kind: "export",
      state: "received",
      owner,
      received_at: "2026-12-02T10:00:00Z",
      due_at: "2027-01-01T10:00:00Z",
      events: [],
    });
    renderScreen();

    await userEvent.click(
      await screen.findByRole("radio", { name: /a copy of your data/i }),
    );
    // No box for words on a copy: a place for data nobody asked to hold.
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    vi.mocked(api.listDataRequests).mockResolvedValue([
      {
        id: "00000000-0000-7000-8000-0000000000d3",
        kind: "export",
        state: "received",
        owner,
        received_at: "2026-12-02T10:00:00Z",
        due_at: "2027-01-01T10:00:00Z",
        events: [],
      },
    ]);
    await userEvent.click(
      screen.getByRole("button", { name: /send request/i }),
    );

    expect(api.fileDataRequest).toHaveBeenCalledWith({ kind: "export" });
    expect(await screen.findByRole("status")).toHaveTextContent(
      /request received/i,
    );
    expect(
      await screen.findByRole("article", { name: /copy of your data/i }),
    ).toBeInTheDocument();
  });

  it("asks what is wrong for a correction, and will not send one without it", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([]);
    vi.mocked(api.fileDataRequest).mockResolvedValue({
      ...answered,
      kind: "correction",
      state: "received",
      events: [],
    });
    renderScreen();

    await userEvent.click(
      await screen.findByRole("radio", { name: /correct something/i }),
    );
    const detail = screen.getByRole("textbox", { name: /what is wrong/i });
    await userEvent.click(
      screen.getByRole("button", { name: /send request/i }),
    );
    expect(api.fileDataRequest).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent(/say what is wrong/i);
    expect(detail).toHaveFocus();

    await userEvent.type(detail, "My surname is Okafor.");
    await userEvent.click(
      screen.getByRole("button", { name: /send request/i }),
    );
    await waitFor(() =>
      expect(api.fileDataRequest).toHaveBeenCalledWith({
        kind: "correction",
        detail: "My surname is Okafor.",
      }),
    );
  });

  it("warns before a deletion that some records may have to be kept", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([]);
    renderScreen();
    await userEvent.click(
      await screen.findByRole("radio", { name: /delete your data/i }),
    );
    expect(screen.getByText(/may have to be kept/i)).toBeInTheDocument();
    // The narrower control, for the person who wants one session gone.
    expect(
      screen.getByRole("link", { name: /delete it from your sessions/i }),
    ).toHaveAttribute("href", "/practice");
  });

  it("needs a choice before it sends anything", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([]);
    renderScreen();
    await userEvent.click(
      await screen.findByRole("button", { name: /send request/i }),
    );
    expect(api.fileDataRequest).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent(
      /choose what you are asking for/i,
    );
  });

  it("shows the server's refusal in its own words", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([]);
    vi.mocked(api.fileDataRequest).mockRejectedValue(
      new ApiError({
        status: 400,
        code: "VALIDATION_FAILED",
        message: "x",
        fieldErrors: { detail: "Only a correction carries words." },
      }),
    );
    renderScreen();
    await userEvent.click(
      await screen.findByRole("radio", { name: /a copy of your data/i }),
    );
    await userEvent.click(
      screen.getByRole("button", { name: /send request/i }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /only a correction carries words/i,
    );
  });

  it("asks a signed-out person to sign in", async () => {
    vi.mocked(api.listDataRequests).mockRejectedValue(
      new ApiError({ status: 401, message: "x" }),
    );
    renderScreen();
    expect(
      await screen.findByRole("heading", { name: /sign in to continue/i }),
    ).toBeInTheDocument();
  });

  it("names any other failure with a reference", async () => {
    vi.mocked(api.listDataRequests).mockRejectedValue(
      new ApiError({ status: 500, message: "x", requestId: "req-5" }),
    );
    renderScreen();
    expect(await screen.findByText(/req-5/)).toBeInTheDocument();
  });

  it("offers an answered export as a file to save, named with its digest", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([exported]);
    vi.mocked(api.downloadDataExport).mockResolvedValue({
      format: "prepeet-data-export/1",
      digest: exported.export!.digest,
      created_at: "2026-12-03T10:00:00Z",
      expires_at: "2099-12-10T10:00:00Z",
      content: '{"format":"prepeet-data-export/1"}',
    });
    const saved: { name: string; size: number }[] = [];
    const originalCreate = URL.createObjectURL;
    URL.createObjectURL = vi.fn((blob: Blob) => {
      saved.push({ name: "", size: blob.size });
      return "blob:export";
    });
    URL.revokeObjectURL = vi.fn();
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(function (this: HTMLAnchorElement) {
        saved[saved.length - 1]!.name = this.download;
      });
    renderScreen();

    const request = await screen.findByRole("article", {
      name: /copy of your data/i,
    });
    expect(within(request).getByText(/available until/i)).toBeInTheDocument();
    expect(within(request).getByText(/e{64}/)).toBeInTheDocument();
    await userEvent.click(
      within(request).getByRole("button", { name: /download your copy/i }),
    );

    await waitFor(() => expect(saved).toHaveLength(1));
    expect(api.downloadDataExport).toHaveBeenCalledWith(exported.id);
    expect(saved[0]!.size).toBe('{"format":"prepeet-data-export/1"}'.length);
    expect(saved[0]!.name).toMatch(/^prepeet-data-.*\.json$/);
    click.mockRestore();
    URL.createObjectURL = originalCreate;
  });

  it("says an expired copy has gone and how to get a fresh one", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([
      {
        ...exported,
        export: {
          ...exported.export!,
          purged: true,
          expires_at: "2026-12-10T10:00:00Z",
        },
      },
    ]);
    renderScreen();
    const request = await screen.findByRole("article", {
      name: /copy of your data/i,
    });
    expect(
      within(request).getByText(/expired on 10 december 2026/i),
    ).toBeInTheDocument();
    expect(
      within(request).queryByRole("button", { name: /download/i }),
    ).not.toBeInTheDocument();
  });

  it("says why a download failed in the server's words", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([exported]);
    vi.mocked(api.downloadDataExport).mockRejectedValue(
      new ApiError({
        status: 410,
        code: "EXPORT_EXPIRED",
        message:
          "This copy has expired and been removed. Make a new request for a fresh one.",
      }),
    );
    renderScreen();
    await userEvent.click(
      await screen.findByRole("button", { name: /download your copy/i }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /make a new request/i,
    );
  });

  it("says a copy made at once is ready rather than when it is due", async () => {
    vi.mocked(api.listDataRequests).mockResolvedValue([]);
    vi.mocked(api.fileDataRequest).mockResolvedValue(exported);
    renderScreen();
    await userEvent.click(
      await screen.findByRole("radio", { name: /a copy of your data/i }),
    );
    await userEvent.click(
      screen.getByRole("button", { name: /send request/i }),
    );
    expect(await screen.findByRole("status")).toHaveTextContent(
      /your copy is ready/i,
    );
  });
});
