import { Suspense } from "react";

import { SessionsScreen } from "@/features/sessions/SessionsScreen";
import { ButtonLink, PageHeader } from "@/shared/components";

/**
 * The candidate's practice home: the whole session history with the way
 * onward from every state, and the wizard for the next one. Suspense wraps
 * the screen because the filter lives in the URL's search params.
 */
export default function PracticePage() {
  return (
    <>
      <PageHeader
        eyebrow="Your practice"
        title="Sessions"
        description="Your practice sessions live here. Nothing an employer can see, ever."
        actions={
          <ButtonLink href="/practice/new">
            Start a practice interview
          </ButtonLink>
        }
      />
      <section aria-label="Session history" className="mt-6">
        <Suspense>
          <SessionsScreen />
        </Suspense>
      </section>
    </>
  );
}
