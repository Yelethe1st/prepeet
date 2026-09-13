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
 * The greeting name comes from the session because nothing else has one. There
 * is no display name on an account, so this uses the local part of the address
 * rather than inventing a first name, and the screen greets somebody by the
 * thing they typed to get in.
 */
export default function DashboardPage() {
  const session = useSession();
  const email = session.user?.email ?? "";
  const name = email.split("@")[0] || "there";

  return <DashboardScreen greetingName={name} />;
}
