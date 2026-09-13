"use client";

import { DashboardScreen } from "@/features/dashboard/DashboardScreen";
import { useSession } from "@/lib/auth/session";

/**
 * The candidate's home: information-architecture's /candidate/dashboard.
 *
 * The screen the prototype opens on and the one route the port never had, so a
 * signed-in candidate had no home at all and landed on whichever list they were
 * sent to. No ticket owned it either; WEB-06's parity sweep does now.
 *
 * The greeting is the person's first name, which identities now carry. It used
 * to be the local part of their address, so the product opened by calling
 * somebody "ui-review" or "daniel.okonkwo". Where nobody has given a name it
 * falls back to the address rather than to a blank, because an empty greeting
 * is worse than an awkward one.
 */
export default function DashboardPage() {
  const session = useSession();
  const user = session.user;
  const name =
    user === null || user === undefined
      ? "there"
      : user.firstName.trim() || user.email || "there";

  return <DashboardScreen greetingName={name} />;
}
