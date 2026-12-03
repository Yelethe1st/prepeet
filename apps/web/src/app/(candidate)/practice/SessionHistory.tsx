"use client";

import { SessionsScreen } from "@/features/sessions/SessionsScreen";
import { StepUp } from "@/features/stepup/StepUp";

/**
 * The session history with the step-up prompt plugged in. A client
 * component of its own because the page is a server component, and a
 * server component cannot hand a client one a function. Composing two
 * features is the route's job, never either feature's.
 */
export function SessionHistory() {
  return <SessionsScreen renderStepUp={(slot) => <StepUp {...slot} />} />;
}
