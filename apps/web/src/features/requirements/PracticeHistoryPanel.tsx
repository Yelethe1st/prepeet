"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import {
  getPracticeHistory,
  getPracticeSuggestions,
  setPersonalisation,
  type PracticeHistory,
} from "@/lib/api/practice";
import { Button } from "@/shared/components";

/**
 * The candidate's practice history as theirs to control (PRG-06): stop
 * using it, see what is held, take a copy.
 *
 * candidate-settings.html has a privacy page with an export request and
 * deletions, but that page has not been ported and most of it has no
 * endpoint. This panel holds the parts that exist, beside the requirements
 * they are mostly about, and the gap is recorded under WEB-06.
 *
 * What is shown as held and what is downloaded come from one read, so they
 * cannot disagree: the download is the answer already on the screen, not a
 * second request that might return something else.
 */
export function PracticeHistoryPanel() {
  const client = useQueryClient();
  const suggestions = useQuery({
    queryKey: ["practice-suggestions"],
    queryFn: getPracticeSuggestions,
  });
  const [open, setOpen] = useState(false);
  const history = useQuery({
    queryKey: ["practice-history"],
    queryFn: getPracticeHistory,
    enabled: open,
  });
  const toggle = useMutation({
    mutationFn: (enabled: boolean) => setPersonalisation(enabled),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ["practice-suggestions"] });
      void client.invalidateQueries({ queryKey: ["practice-history"] });
    },
  });

  return (
    <div className="space-y-4 rounded-lg border border-border bg-surface p-4">
      <div>
        <h3 className="text-sm font-semibold">Using your history</h3>
        {suggestions.isPending ? (
          <p className="mt-1 text-sm text-fg-3">Loading…</p>
        ) : suggestions.isError ? (
          <p className="mt-1 text-sm text-fg-3">
            Whether your history is in use could not be loaded. It is stored and
            unchanged; only this view failed.
          </p>
        ) : (
          <>
            <p className="mt-1 text-sm text-fg-2">
              {suggestions.data.personalisation_enabled
                ? "Your past sessions decide which competencies a new session reaches first and what is suggested to you next."
                : "Your history is not being used: sessions follow each plan's own order and nothing is suggested from it."}{" "}
              Nothing is deleted either way.
            </p>
            <div className="mt-2">
              <Button
                size="sm"
                variant="secondary"
                busy={toggle.isPending}
                busyLabel="Saving…"
                onClick={() =>
                  toggle.mutate(!suggestions.data.personalisation_enabled)
                }
              >
                {suggestions.data.personalisation_enabled
                  ? "Stop using my history"
                  : "Use my history again"}
              </Button>
            </div>
            {toggle.isError ? (
              <p role="alert" className="mt-2 text-sm">
                That could not be changed. Your setting is as it was; try again.
              </p>
            ) : null}
          </>
        )}
      </div>

      <div>
        <h3 className="text-sm font-semibold">What is held</h3>
        <p className="mt-1 text-sm text-fg-2">
          Everything kept about your practice, visible only to you. To delete a
          requirement and every result recorded against it, erase it on its card
          above.
        </p>
        <div className="mt-2">
          <Button
            size="sm"
            variant="secondary"
            aria-expanded={open}
            onClick={() => setOpen(!open)}
          >
            {open ? "Hide what is held" : "Show what is held"}
          </Button>
        </div>
        {open ? <Held history={history} /> : null}
      </div>
    </div>
  );
}

function Held({
  history,
}: {
  history: {
    isPending: boolean;
    isError: boolean;
    data: PracticeHistory | undefined;
  };
}) {
  if (history.isPending) {
    return <p className="mt-2 text-sm text-fg-3">Loading…</p>;
  }
  if (history.isError || history.data === undefined) {
    return (
      <p className="mt-2 text-sm text-fg-3">
        Your history could not be loaded. Nothing is lost; only this view
        failed.
      </p>
    );
  }
  const data = history.data;
  return (
    <div className="mt-3" data-testid="history-held">
      <ul className="list-disc space-y-1 pl-5 text-sm">
        <li>
          {count(data.requirements.length, "requirement")}, with{" "}
          {count(data.criteria_versions.length, "version")} of what they look
          for
        </li>
        <li>{count(data.outcomes.length, "requirement result")}</li>
        <li>{count(data.self_reports.length, "confidence rating")} you gave</li>
        <li>{count(data.observations.length, "competency reading")}</li>
      </ul>
      <div className="mt-3">
        <Button size="sm" onClick={() => download(data)}>
          Download a copy
        </Button>
      </div>
    </div>
  );
}

/** "1 requirement", "2 requirements", "0 requirements". */
function count(n: number, noun: string): string {
  return `${n} ${noun}${n === 1 ? "" : "s"}`;
}

/** Save the answer on screen as a JSON file. */
function download(history: PracticeHistory) {
  const blob = new Blob([JSON.stringify(history, null, 2)], {
    type: "application/json",
  });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `practice-history-${history.exported_at.slice(0, 10)}.json`;
  link.click();
  URL.revokeObjectURL(url);
}
