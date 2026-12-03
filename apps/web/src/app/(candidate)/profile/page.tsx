import { CvSection } from "@/features/profile/CvSection";
import { EvidenceBankSection } from "@/features/profile/EvidenceBankSection";
import { NameSection } from "@/features/profile/NameSection";
import { NotificationSection } from "@/features/profile/NotificationSection";
import { PageHeader } from "@/shared/components";

/**
 * The candidate's profile: the CV, and what extraction read from it, span by
 * span, for them to confirm or correct, and the private evidence bank they
 * rehearse from (PRO-05). The rest of the prototype's profile screen, career
 * context and goals, arrives with its own tickets; this page grows around
 * these sections rather than being rebuilt.
 */
export default function ProfilePage() {
  return (
    <>
      <PageHeader
        title="Profile"
        description="Your CV and what we parsed from it. Parsing proposes; you decide - every fact shows where it came from, and your word is the one that counts."
      />
      {/*
        First, because it is the shortest thing on the page and the one a new
        account most likely came here to change. The name is on the identity
        rather than on this profile, so it goes through its own endpoint; it
        lives on this screen because this is where somebody looks for it.
      */}
      <section aria-labelledby="name-heading" className="mt-6">
        <h2 id="name-heading" className="text-lg font-semibold">
          What we call you
        </h2>
        <p className="mt-1 max-w-[640px] text-sm leading-[1.5] text-fg-2">
          Used to greet you and, in a workspace, to show colleagues who you are.
        </p>
        <div className="mt-4 rounded-lg border border-border bg-surface p-5">
          <NameSection />
        </div>
      </section>

      <section aria-label="Your CV" className="mt-8">
        <CvSection />
      </section>
      <section
        id="evidence-bank"
        aria-labelledby="evidence-bank-heading"
        className="mt-8"
      >
        <h2 id="evidence-bank-heading" className="text-lg font-semibold">
          Evidence bank
        </h2>
        <div className="mt-2">
          <EvidenceBankSection />
        </div>
      </section>
      <section aria-labelledby="notifications-heading" className="mt-8">
        <h2 id="notifications-heading" className="text-lg font-semibold">
          When we write to you
        </h2>
        <p className="mt-1 max-w-[640px] text-sm leading-[1.5] text-fg-2">
          What we contact you about, and the hours you would rather we did not.
        </p>
        <div className="mt-4 rounded-lg border border-border bg-surface p-5">
          <NotificationSection />
        </div>
      </section>
    </>
  );
}
