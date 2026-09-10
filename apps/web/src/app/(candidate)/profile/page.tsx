import { CvSection } from "@/features/profile/CvSection";
import { NotificationSection } from "@/features/profile/NotificationSection";

/**
 * The candidate's profile: the CV, and what extraction read from it, span by
 * span, for them to confirm or correct. The rest of the prototype's profile
 * screen - career context, goals, the evidence bank - arrives with its own
 * tickets; this page grows around this section rather than being rebuilt.
 */
export default function ProfilePage() {
  return (
    <>
      <div className="page-header">
        <div>
          <h1>Profile</h1>
          <p className="page-desc">
            Your CV and what we parsed from it. Parsing proposes; you decide -
            every fact shows where it came from, and your word is the one that
            counts.
          </p>
        </div>
      </div>
      <section aria-label="Your CV" className="mt-6">
        <CvSection />
      </section>
      <section aria-labelledby="notifications-heading" className="mt-8">
        <h2 id="notifications-heading" className="text-lg font-semibold">
          When we write to you
        </h2>
        <p className="page-desc mt-1">
          What we contact you about, and the hours you would rather we did not.
        </p>
        <div className="mt-4 rounded-lg border border-border bg-surface p-5">
          <NotificationSection />
        </div>
      </section>
    </>
  );
}
