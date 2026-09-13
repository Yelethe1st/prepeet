"use client";

import { useMutation } from "@tanstack/react-query";
import { useState } from "react";

import { saveName } from "@/lib/auth/api";
import { useSession } from "@/lib/auth/session";
import { Button, Field, Input } from "@/shared/components";

/** The longest name the server stores. Mirrored from identity.maxNameLength. */
const MAXIMUM = 80;

/**
 * What the product calls you, and the one place you can change it.
 *
 * The name is on the identity rather than on the candidate profile, so this
 * section sits on the profile screen but does not go through the profile
 * endpoint. That is the right split rather than an awkward one: a recruiter has
 * a name too, and the candidate profile is a record no tenant can see, so a name
 * stored there could never appear in the member list or the re-review queue
 * where a name is most wanted.
 *
 * Both halves are sent together and either may be cleared. A person who does not
 * want to be named here is entitled to that, and everything that shows a name
 * falls back to the address rather than to a blank.
 *
 * The session is re-read after a successful save rather than patched locally.
 * The shell, the greeting and this form all read the same session, and three
 * copies of a name is three chances for one of them to be stale; the server's
 * answer is also the normalised one, so a name typed with a trailing space
 * comes back without it.
 */
export function NameSection() {
  const session = useSession();
  const [first, setFirst] = useState(session.user?.firstName ?? "");
  const [last, setLast] = useState(session.user?.lastName ?? "");
  const [saved, setSaved] = useState(false);

  const save = useMutation({
    mutationFn: () => saveName({ first_name: first, last_name: last }),
    onSuccess: async (stored) => {
      setFirst(stored.first_name);
      setLast(stored.last_name);
      setSaved(true);
      await session.refresh();
    },
  });

  const tooLong = first.length > MAXIMUM || last.length > MAXIMUM;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        setSaved(false);
        if (!tooLong) save.mutate();
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="First name" name="first-name">
          {(props) => (
            <Input
              {...props}
              value={first}
              autoComplete="given-name"
              onChange={(event) => {
                setFirst(event.target.value);
                setSaved(false);
              }}
              data-testid="first-name"
            />
          )}
        </Field>
        <Field label="Last name" name="last-name">
          {(props) => (
            <Input
              {...props}
              value={last}
              autoComplete="family-name"
              onChange={(event) => {
                setLast(event.target.value);
                setSaved(false);
              }}
              data-testid="last-name"
            />
          )}
        </Field>
      </div>

      <p className="text-xs text-fg-3">
        Leaving both empty is allowed. Where you have not given a name, Prepeet
        shows the address you signed in with instead.
      </p>

      <div className="flex flex-wrap items-center gap-3">
        <Button type="submit" busy={save.isPending} disabled={tooLong}>
          Save your name
        </Button>
        {tooLong && (
          <p className="text-xs text-danger-fg" role="alert">
            A name cannot be longer than {MAXIMUM} characters.
          </p>
        )}
        {save.isError && (
          <p className="text-xs text-danger-fg" role="alert">
            That could not be saved. Your name is unchanged.
          </p>
        )}
        {saved && !save.isPending && (
          <p className="text-xs text-fg-3" role="status">
            Saved.
          </p>
        )}
      </div>
    </form>
  );
}
