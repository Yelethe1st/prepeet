"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { Badge, Button, Card, CardBody, CardHeader } from "@/shared/components";

import {
  listImprovementConsents,
  withdrawImprovementConsent,
  type ImprovementWithdrawal,
} from "./api";

/**
 * The optional improvement consent, and where it is withdrawn (SEC-04).
 *
 * The prepare screen asks whether a practice session may be used to improve
 * Prepeet, off unless switched on, and says "you can change your mind for
 * past sessions at any time in privacy settings". This is that place. Each
 * session the person allowed is listed with its standing; withdrawing says in
 * words what it stopped and what it kept, in the server's own sentences, so
 * the account cannot drift from what actually happened.
 *
 * No prototype screen draws this; it is the plainest list that does the job.
 *
 * A person with no practice capability, such as a screening-only candidate,
 * reads this page too. The section is not theirs, so it renders nothing
 * rather than an error about a feature they never had.
 */
export function ImprovementConsents() {
  const client = useQueryClient();
  const consents = useQuery({
    queryKey: ["improvement-consents"],
    queryFn: listImprovementConsents,
    retry: false,
  });
  const withdraw = useMutation({
    mutationFn: (sessionId: string) => withdrawImprovementConsent(sessionId),
    onSuccess: () =>
      void client.invalidateQueries({ queryKey: ["improvement-consents"] }),
  });

  if (consents.isPending || consents.isError) {
    return null;
  }

  return (
    <Card>
      <CardHeader>
        <h2 id="improvement-heading">Improving Prepeet with your practice</h2>
      </CardHeader>
      <CardBody>
        <p className="text-sm text-fg-2">
          Practice sessions you let Prepeet use to improve its interviewing. You
          can withdraw any of them, and it applies from that moment.
        </p>

        {withdraw.data ? <Told withdrawal={withdraw.data} /> : null}
        {withdraw.isError ? (
          <p
            role="alert"
            className="mt-3 rounded-md border border-border bg-surface-2 px-3 py-2 text-sm"
          >
            That withdrawal did not go through, so nothing changed. Try again.
          </p>
        ) : null}

        {consents.data.length === 0 ? (
          <p className="mt-3 text-sm text-fg-2">
            You have not let any practice session be used to improve Prepeet.
            The prepare screen asks each time, and the answer is no unless you
            switch it on.
          </p>
        ) : (
          <ul className="mt-3 space-y-2">
            {consents.data.map((consent) => (
              <li
                key={consent.session_id}
                data-testid={`consent-${consent.session_id}`}
                className="flex flex-wrap items-center gap-3 rounded-md border border-border p-3"
              >
                <span className="text-sm font-semibold">
                  {consent.given_at
                    ? `Practice session from ${day(consent.given_at)}`
                    : "Practice session"}
                </span>
                {consent.permitted ? (
                  <>
                    <Badge tone="info">Allowed</Badge>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={withdraw.isPending}
                      onClick={() => withdraw.mutate(consent.session_id)}
                    >
                      Withdraw for this session
                    </Button>
                  </>
                ) : (
                  <span className="text-sm text-fg-2">
                    {consent.withdrawn_at
                      ? `Withdrawn ${day(consent.withdrawn_at)}`
                      : "Withdrawn"}
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
      </CardBody>
    </Card>
  );
}

/** What the withdrawal stopped and kept, in the server's words. */
function Told({ withdrawal }: { withdrawal: ImprovementWithdrawal }) {
  return (
    <div
      role="status"
      className="mt-3 space-y-1 rounded-md border border-border bg-surface-2 px-3 py-2 text-sm"
    >
      <p>{withdrawal.stopped}</p>
      <p>{withdrawal.retained}</p>
    </div>
  );
}

/** A day as the rest of the product writes it: "4 December". */
function day(iso: string): string {
  return new Date(iso).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "long",
    timeZone: "UTC",
  });
}
