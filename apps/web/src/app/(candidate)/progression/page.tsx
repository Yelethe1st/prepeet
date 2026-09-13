import { ProgressionSection } from "@/features/progression/ProgressionSection";
import { ButtonLink, PageHeader } from "@/shared/components";

/**
 * Progression: information-architecture's /candidate/progression, and PRG-04's
 * second screen. The endpoints have been served since PRG-02; the screen had
 * never been built, which is why the ticket's own prose contradicted itself
 * about whether it was done.
 */
export default function ProgressionPage() {
  return (
    <>
      <PageHeader
        eyebrow="Your practice"
        title="Progression"
        description="Which way each competency has moved, and what the readings behind it do and do not support. Nothing here is drawn from fewer readings than it takes to mean something."
        actions={
          <ButtonLink href="/practice/new">Start an interview</ButtonLink>
        }
      />
      <section aria-label="Your progression" className="mt-6">
        <ProgressionSection />
      </section>
    </>
  );
}
