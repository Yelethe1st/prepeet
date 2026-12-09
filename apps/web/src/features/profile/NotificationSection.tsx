"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { ApiError } from "@/lib/api/client";
import { Button, Checkbox, Input } from "@/shared/components";

import { getProfile, saveProfile, type CandidateProfile } from "./api";

/**
 * When we may write to you, and when we may not (PRC-05, PRO-01).
 *
 * Two decisions, kept apart because they are different questions. Being
 * nudged to practise is somebody else's idea; being told your own results
 * are ready is news you are waiting for, and plenty of people want the
 * second and not the first.
 *
 * Quiet hours defer rather than drop. A message due at three in the
 * morning arrives when the window ends, because the news is still wanted.
 * The screen says so, so nobody sets a window expecting to lose messages
 * and then wonders where they went.
 */
export function NotificationSection() {
  const profile = useQuery({ queryKey: ["profile"], queryFn: getProfile });
  const client = useQueryClient();
  const save = useMutation({
    mutationFn: (next: CandidateProfile) => saveProfile(next),
    onSuccess: () => client.invalidateQueries({ queryKey: ["profile"] }),
  });

  // The edits in progress, seeded from what was loaded.
  //
  // Held as an override rather than copied in an effect: copying server
  // state into local state on arrival is the cascading render React now
  // warns about, and it also loses a save that lands while somebody is
  // typing. Undefined here means "nothing edited yet", and the loaded
  // profile answers instead.
  const [edited, setEdited] = useState<CandidateProfile | undefined>();
  const draft = edited ?? profile.data;
  const refusal = saveRefusal(save.error);

  // The failure first, and the order matters. A failed read leaves the
  // query with no data, so checking the pending branch first would render
  // "loading" forever and never reach this: somebody would watch a
  // spinner that had already given up. A test asks for these words.
  if (profile.error) {
    return (
      <p className="text-sm text-fg-2">
        Your preferences could not be loaded. They are stored and unchanged;
        only this view failed.
      </p>
    );
  }
  if (profile.isPending || !draft) {
    return <p className="text-sm text-fg-2">Loading your preferences.</p>;
  }

  const quiet = draft.quiet_hours;
  const update = (next: Partial<CandidateProfile>) =>
    setEdited({ ...draft, ...next });

  return (
    <form
      className="space-y-4"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate(draft);
      }}
    >
      <fieldset className="space-y-2">
        <legend className="text-sm font-semibold">
          What we write to you about
        </legend>
        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={draft.notify_results ?? true}
            onChange={(event) =>
              update({ notify_results: event.target.checked })
            }
            data-testid="notify-results"
          />
          Tell me when my own results are ready
        </label>
        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={draft.notify_practice_reminders}
            onChange={(event) =>
              update({ notify_practice_reminders: event.target.checked })
            }
            data-testid="notify-reminders"
          />
          Remind me to practise
        </label>
        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={draft.notify_product_updates}
            onChange={(event) =>
              update({ notify_product_updates: event.target.checked })
            }
            data-testid="notify-updates"
          />
          Tell me about changes to the product
        </label>
        <p className="text-xs text-fg-3">
          Sign-in links and account emails are how the account works and are not
          affected by any of these.
        </p>
      </fieldset>

      <fieldset className="space-y-2">
        <legend className="text-sm font-semibold">Quiet hours</legend>
        <p className="text-xs text-fg-3">
          A message due inside this window arrives when the window ends. Nothing
          is dropped: the news is still yours, it just does not arrive at three
          in the morning.
        </p>
        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={Boolean(quiet)}
            onChange={(event) =>
              update({
                quiet_hours: event.target.checked
                  ? { start_minute: 22 * 60, end_minute: 7 * 60 }
                  : undefined,
              })
            }
            data-testid="quiet-hours-on"
          />
          I have quiet hours
        </label>
        {quiet && (
          <div className="flex flex-wrap items-center gap-3 text-sm">
            <label className="flex items-center gap-2">
              From
              <Input
                type="time"
                value={asTime(quiet.start_minute)}
                onChange={(event) =>
                  update({
                    quiet_hours: {
                      ...quiet,
                      start_minute: asMinutes(event.target.value),
                    },
                  })
                }
                data-testid="quiet-from"
              />
            </label>
            <label className="flex items-center gap-2">
              until
              <Input
                type="time"
                value={asTime(quiet.end_minute)}
                onChange={(event) =>
                  update({
                    quiet_hours: {
                      ...quiet,
                      end_minute: asMinutes(event.target.value),
                    },
                  })
                }
                data-testid="quiet-until"
              />
            </label>
            <label className="flex items-center gap-2">
              in
              <Input
                type="text"
                value={quiet.time_zone ?? ""}
                placeholder={guessZone()}
                onChange={(event) =>
                  update({
                    quiet_hours: { ...quiet, time_zone: event.target.value },
                  })
                }
                aria-invalid={
                  refusal.field === "quiet_hours.time_zone" || undefined
                }
                data-testid="quiet-zone"
              />
            </label>
          </div>
        )}
      </fieldset>

      <div className="flex items-center gap-3">
        <Button type="submit" busy={save.isPending}>
          Save preferences
        </Button>
        {save.isSuccess && (
          <span className="text-sm text-fg-2" data-testid="saved">
            Saved.
          </span>
        )}
        {save.isError && (
          <span className="text-sm text-fg-2" data-testid="save-failed">
            {refusal.message ?? "That did not save. Nothing was changed."}
          </span>
        )}
      </div>
    </form>
  );
}

/** Minutes from midnight as the input's own HH:MM. */
function asTime(minute: number): string {
  const hours = String(Math.floor(minute / 60)).padStart(2, "0");
  return `${hours}:${String(minute % 60).padStart(2, "0")}`;
}

/** HH:MM back to minutes from midnight. */
function asMinutes(value: string): number {
  const [hours, minutes] = value.split(":").map(Number);
  return (hours ?? 0) * 60 + (minutes ?? 0);
}

/**
 * The browser's own zone, offered as a placeholder rather than filled in.
 *
 * A zone we guessed and saved would be a setting somebody never made,
 * quietly deciding when they are asleep. Shown as a suggestion, typed by
 * the person, validated by the server.
 */
function guessZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone ?? "UTC";
  } catch {
    return "UTC";
  }
}

/**
 * Says which setting a refused save was about, in this screen's words.
 *
 * Keyed by the field the server names rather than by its message: the
 * message is written for logs, with the internal code in it, and a person
 * fixing a typo needs to be told what a valid answer looks like.
 */
const fieldMessages: Record<string, string> = {
  "quiet_hours.time_zone":
    "That time zone is not one we recognise, so nothing was changed. Use a place name like Europe/London.",
  quiet_hours:
    "Quiet hours need both a start and an end time, so nothing was changed.",
};

function saveRefusal(error: unknown): { field?: string; message?: string } {
  if (!(error instanceof ApiError)) {
    return {};
  }
  for (const field of Object.keys(error.fieldErrors)) {
    if (fieldMessages[field]) {
      return { field, message: fieldMessages[field] };
    }
  }
  return {};
}
