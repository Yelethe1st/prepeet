"use client";

import { useState } from "react";

import { useSession } from "@/lib/auth/session";

import { PlanEditor } from "./PlanEditor";
import { PlanLibraryScreen } from "./PlanLibraryScreen";
import type { PlanVersion } from "./api";
import type { PlanBody } from "./document";

/**
 * The library and the editor, as one destination.
 *
 * Editing is entered from a plan rather than from a blank page, because a plan
 * written from nothing is a plan whose stage structure somebody had to invent,
 * and the structure is the part an administrator least wants to design. A
 * template or an existing version is always the starting point.
 *
 * The viewer's own id reaches the library because one lifecycle step depends
 * on it: the registry refuses a publish whose actor drafted the version, so a
 * publish button shown to its author is a button that is always refused for
 * the one person most likely to press it.
 */
export function PlansScreen() {
  const session = useSession();
  const [editing, setEditing] = useState<PlanVersion | null>(null);

  if (!editing) {
    return (
      <PlanLibraryScreen
        viewerId={session.user?.id ?? ""}
        onEdit={setEditing}
      />
    );
  }

  const body = editing.body as unknown as PlanBody | undefined;
  if (!body) {
    // A version whose document did not come back cannot be edited into a new
    // one: the editor would start from nothing and save a plan that shared
    // only a name with the one it claimed to revise.
    return (
      <div className="space-y-3">
        <p role="alert" className="text-sm text-fg-2">
          That version&rsquo;s document could not be read, so it cannot be used
          as a starting point.
        </p>
        <button
          type="button"
          className="text-sm underline"
          onClick={() => setEditing(null)}
        >
          Back to the plans
        </button>
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <button
        type="button"
        className="text-sm underline"
        onClick={() => setEditing(null)}
      >
        Back to the plans
      </button>
      <PlanEditor
        reference={editing.reference}
        startingBody={body}
        startingVersion={editing.version}
        onDrafted={() => setEditing(null)}
      />
    </div>
  );
}
