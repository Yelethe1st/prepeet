"use client";

import { useQuery } from "@tanstack/react-query";

import { getSkills } from "@/lib/api/skills";
import { ApiError } from "@/lib/api/client";
import { Button } from "@/shared/components";
import {
  ErrorState,
  LoadingSurface,
  SkeletonBlock,
  SkeletonText,
} from "@/shared/states";

import { ProgressionScreen } from "./ProgressionScreen";

/**
 * Loads the competency history and hands it to the progression screen.
 *
 * The same read as the skills screen, deliberately. Skills answers "where do I
 * stand"; progression answers "which way has it gone", and both are the same
 * evidence in a different order. A second endpoint serving the same rows in a
 * different shape would be two things to keep in step, and the first time they
 * disagreed a candidate would be shown two different histories of themselves.
 *
 * The query key is shared for the same reason, so opening one screen after the
 * other reads a cache rather than the network.
 */
export function ProgressionSection() {
  const skills = useQuery({ queryKey: ["skills"], queryFn: getSkills });

  if (skills.isPending) {
    return (
      <LoadingSurface label="your progression">
        <SkeletonText width="50" />
        <SkeletonBlock />
      </LoadingSurface>
    );
  }

  if (skills.isError) {
    return (
      <ErrorState
        what="Your progression could not be loaded"
        safe="Every reading is stored and unchanged; only this view failed."
        reference={
          skills.error instanceof ApiError && skills.error.requestId
            ? skills.error.requestId
            : "none"
        }
        action={
          <Button type="button" onClick={() => void skills.refetch()}>
            Try again
          </Button>
        }
      />
    );
  }

  return <ProgressionScreen history={skills.data} />;
}
