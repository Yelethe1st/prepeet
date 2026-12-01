"use client";

import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";

import { Check, Mic, Search, SearchX } from "lucide-react";

import { ApiError } from "@/lib/api/client";
import { listRequirements } from "@/lib/api/requirements";
import {
  Button,
  Card,
  CardBody,
  CardHeader,
  Icon,
  Input,
} from "@/shared/components";
import {
  ErrorState,
  LoadingSurface,
  SkeletonBlock,
  SkeletonText,
} from "@/shared/states";

import { createInterview, fetchCatalogue, fetchPracticeConsent } from "./api";
import { Stepper } from "./Stepper";
import type { CreateInterviewRequest, PracticeConsent } from "./api";
import {
  STEPS,
  disciplineOf,
  minutesFor,
  personasFor,
  shapesFor,
  stepFor,
  MAX_JOB_DESCRIPTION,
  MAX_REQUIREMENTS,
  stepProblem,
  trimSelection,
  type Catalogue,
  type Selection,
} from "./rules";

/**
 * The practice configuration wizard - CAT-04, from the prototype's
 * candidate-start-interview screen.
 *
 * Every option comes from the catalogue endpoints; nothing here knows a
 * discipline's name. Each step is addressable (the URL carries the step and
 * the selection, so a copied link restores both), validated independently
 * (advancing is refused with the problem named and focused), and nothing
 * entered is ever discarded - a refusal, local or server, returns to the
 * offending step with every other choice intact. The wizard only speaks
 * practice; the screening refusal is the server's, and stronger there.
 */
export function Wizard({
  initialStep,
  initialSelection,
}: {
  initialStep?: number;
  initialSelection?: Record<string, string>;
}) {
  const catalogue = useQuery({
    queryKey: ["catalogue"],
    queryFn: fetchCatalogue,
  });
  const consent = useQuery({
    queryKey: ["practice-consent"],
    queryFn: fetchPracticeConsent,
  });

  const [step, setStep] = useState(boundStep(initialStep));
  /*
   * The furthest step reached, which is what makes the stepper navigable
   * backwards and only backwards. It rises with `step` and never falls, so
   * returning to step one to change a role does not un-answer steps two and
   * three: they were answered, and the selection still holds them.
   */
  const [furthest, setFurthest] = useState(boundStep(initialStep));
  const [selection, setSelection] = useState<Selection>(() => ({
    role: initialSelection?.role,
    shape: initialSelection?.shape,
    persona: initialSelection?.persona,
    minutes: initialSelection?.minutes
      ? Number(initialSelection.minutes)
      : undefined,
  }));
  const [problem, setProblem] = useState<string | null>(null);
  const problemRef = useRef<HTMLParagraphElement>(null);
  // The recording choice, defaulting to the prototype's: audio and
  // transcript. The consent text beside it is what makes the default a
  // choice rather than a silence.
  const [recording, setRecording] = useState<
    "audio_and_transcript" | "transcript_only"
  >("audio_and_transcript");

  // The URL mirrors the state so the step is addressable and a reload or a
  // shared link restores everything entered. Replace rather than push: the
  // browser's back button leaves the wizard, it does not unpick choices.
  useEffect(() => {
    const parameters = new URLSearchParams();
    parameters.set("step", String(step));
    if (selection.role) parameters.set("role", selection.role);
    if (selection.shape) parameters.set("shape", selection.shape);
    if (selection.persona) parameters.set("persona", selection.persona);
    if (selection.minutes) parameters.set("minutes", String(selection.minutes));
    window.history.replaceState(null, "", `?${parameters.toString()}`);
  }, [step, selection]);

  // A freshly shown problem takes focus, so keyboard and screen-reader
  // users land on what blocked them rather than hunting for it.
  useEffect(() => {
    if (problem) {
      problemRef.current?.focus();
    }
  }, [problem]);

  const create = useMutation({
    mutationFn: (request: CreateInterviewRequest) => createInterview(request),
    onError: (error: unknown) => {
      if (error instanceof ApiError) {
        const [field, message] = Object.entries(error.fieldErrors)[0] ?? [];
        if (field && message) {
          // The server refused a combination: return to the field's own
          // step with the refusal focused and everything else preserved. A
          // stale consent version additionally refetches the text, so what
          // is shown is what the next attempt agrees to.
          if (field === "recording.consent_version") {
            void consent.refetch();
          }
          setStep(stepFor(field));
          setProblem(message);
          return;
        }
      }
      setProblem(
        "The interview could not be created. Nothing you chose is lost; try again.",
      );
    },
  });

  if (catalogue.isPending || consent.isPending) {
    return (
      <LoadingSurface label="the catalogue">
        <SkeletonText width="50" />
        <SkeletonBlock />
        <SkeletonBlock />
      </LoadingSurface>
    );
  }
  if (catalogue.isError || consent.isError) {
    const failure = catalogue.isError ? catalogue.error : consent.error;
    return (
      <ErrorState
        what="The catalogue could not be loaded"
        safe="Nothing about your account is affected; the interview options just did not arrive."
        reference={
          failure instanceof ApiError && failure.requestId
            ? failure.requestId
            : "none"
        }
        action={
          <Button type="button" onClick={() => void catalogue.refetch()}>
            Try again
          </Button>
        }
      />
    );
  }
  const data = catalogue.data;
  const consentDocument = consent.data;

  if (create.isSuccess) {
    return (
      <section aria-labelledby="composed-heading" className="max-w-[560px]">
        <h2 id="composed-heading" className="text-lg font-semibold">
          Your interview is being composed
        </h2>
        <p className="mt-2 text-sm text-fg-2">
          We are pinning the exact plan, questions and interviewer configuration
          for this session. Head to the prepare screen for the brief, the device
          checks and consent - nothing is recorded until you press start there.
        </p>
        <a
          className="mt-4 inline-flex items-center rounded-md bg-primary px-4 py-2 text-sm font-semibold text-primary-fg"
          href={`/session/${create.data.id}/prepare`}
        >
          Go to the prepare screen
        </a>
        <p className="mt-2 font-mono text-2xs text-fg-3">
          Session {create.data.id}
        </p>
      </section>
    );
  }

  const choose = (change: Partial<Selection>) => {
    setProblem(null);
    setSelection((previous) => trimSelection(data, { ...previous, ...change }));
  };

  const advance = () => {
    const blocked = stepProblem(data, selection, step);
    if (blocked) {
      setProblem(blocked);
      return;
    }
    setProblem(null);
    setStep((previous) => {
      const next = Math.min(previous + 1, STEPS.length);
      setFurthest((reached) => Math.max(reached, next));
      return next;
    });
  };

  const submit = () => {
    setProblem(null);
    create.mutate({
      mode: "practice",
      discipline: disciplineOf(data, selection.role),
      role: selection.role ?? "",
      shape: selection.shape ?? "",
      minutes: selection.minutes ?? 0,
      persona: selection.persona ?? "",
      // Omitted rather than sent empty. An absent description and a blank one
      // are the same thing to a person and different things in a stored
      // config, and the second would record that this interview had been
      // grounded in nothing.
      ...(selection.jobDescription?.trim()
        ? { job_description: selection.jobDescription.trim() }
        : {}),
      // Omitted when none were chosen, for the same reason: no requirements
      // and an empty list are one thing to a person.
      ...(selection.requirementIds?.length
        ? { requirement_ids: selection.requirementIds }
        : {}),
      recording: {
        preference: recording,
        consent_version: consentDocument.version,
      },
    });
  };

  return (
    <div>
      <Stepper
        steps={STEPS}
        current={step}
        furthest={furthest}
        onGoTo={(destination) => {
          setProblem(null);
          setStep(destination);
        }}
      />

      {/*
        `grid-main-aside`: the step being answered, and the summary beside it.
        One column below the breakpoint, with the summary after the step rather
        than before it, because on a phone the thing to answer comes first.
      */}
      <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_340px]">
        <div className="min-w-0">
          <Card>
            <CardBody>
              <h2 className="text-md font-semibold">{STEPS[step - 1]}</h2>

              <div className="mt-4">
                {step === 1 ? (
                  <RoleStep
                    catalogue={data}
                    selection={selection}
                    choose={choose}
                  />
                ) : null}
                {step === 2 ? (
                  <ShapeStep
                    catalogue={data}
                    selection={selection}
                    choose={choose}
                  />
                ) : null}
                {step === 3 ? (
                  <PersonaStep
                    catalogue={data}
                    selection={selection}
                    choose={choose}
                  />
                ) : null}
                {step === 4 ? (
                  <LengthStep
                    catalogue={data}
                    selection={selection}
                    choose={choose}
                  />
                ) : null}
                {step === 5 ? (
                  <JobStep selection={selection} choose={choose} />
                ) : null}
                {step === 6 ? (
                  <ReviewStep
                    catalogue={data}
                    selection={selection}
                    consent={consentDocument}
                    recording={recording}
                    onRecording={setRecording}
                  />
                ) : null}
              </div>

              {problem ? (
                <p
                  ref={problemRef}
                  tabIndex={-1}
                  role="alert"
                  className="mt-4 text-sm font-semibold text-danger"
                >
                  {problem}
                </p>
              ) : null}
            </CardBody>
          </Card>

          <div className="mt-6 flex gap-2">
            {step > 1 ? (
              <Button
                type="button"
                variant="secondary"
                onClick={() => {
                  setProblem(null);
                  setStep((previous) => Math.max(previous - 1, 1));
                }}
              >
                Back
              </Button>
            ) : null}
            {step < STEPS.length ? (
              <Button type="button" onClick={advance}>
                Continue
              </Button>
            ) : (
              <Button
                type="button"
                size="lg"
                onClick={submit}
                busy={create.isPending}
              >
                Start composing
              </Button>
            )}
          </div>
        </div>

        <SetupSummary catalogue={data} selection={selection} step={step} />
      </div>
    </div>
  );
}

function boundStep(step: number | undefined): number {
  if (!step || step < 1) {
    return 1;
  }
  return Math.min(step, STEPS.length);
}

/** One radio card group, labelled by the step. */
/**
 * What has been chosen so far, beside the step being answered.
 *
 * The prototype keeps it in a sticky rail and the reason is the sixth step: a
 * person reviewing their setup should not have to remember what they picked
 * four screens ago, and a wizard that only shows the answer at the end is one
 * people walk backwards through to check.
 *
 * A row appears when its question has been answered and not before. "Interviewer
 * — none" is a row claiming a question was answered with nothing, and there are
 * six of them on the first step, which is a panel of blanks where a summary
 * should be.
 */
function SetupSummary({
  catalogue,
  selection,
  step,
}: {
  catalogue: Catalogue;
  selection: Selection;
  step: number;
}) {
  const role = catalogue.roles.find((item) => item.id === selection.role);
  const shape = catalogue.shapes.find((item) => item.id === selection.shape);
  const persona = catalogue.personas.find(
    (item) => item.id === selection.persona,
  );

  const rows: { label: string; value: string }[] = [];
  if (role) rows.push({ label: "Role", value: role.title });
  if (shape) rows.push({ label: "Shape", value: shape.name });
  if (persona) rows.push({ label: "Interviewer", value: persona.name });
  if (selection.minutes !== undefined) {
    rows.push({ label: "Length", value: `${selection.minutes} minutes` });
  }

  return (
    <aside
      className="flex min-w-0 flex-col gap-4 xl:sticky xl:top-[76px]"
      aria-label="Setup summary"
    >
      <Card>
        <CardHeader>
          <h2 className="text-sm">Your setup</h2>
        </CardHeader>
        <CardBody>
          {rows.length === 0 ? (
            <p className="text-sm text-fg-2" data-testid="setup-summary">
              Nothing chosen yet. What you pick appears here as you go.
            </p>
          ) : (
            <dl
              className="flex flex-col gap-2 text-sm"
              data-testid="setup-summary"
            >
              {rows.map((row) => (
                <div key={row.label} className="flex flex-col">
                  <dt className="text-xs text-fg-3">{row.label}</dt>
                  <dd className="font-medium text-fg">{row.value}</dd>
                </div>
              ))}
            </dl>
          )}

          <div className="mt-4 border-t border-border-subtle pt-4">
            {/*
              A progress bar and the count beside it. The bar is decoration
              with no role of its own, because the sentence under it is the
              reading: a bar announced as a meter would say "20 percent" where
              a person needs "step 1 of 6".
            */}
            <div
              className="h-2 overflow-hidden rounded-pill bg-surface-3"
              aria-hidden="true"
            >
              <span
                className="block h-full rounded-pill bg-primary transition-[width]"
                style={{ width: `${Math.round((step / STEPS.length) * 100)}%` }}
              />
            </div>
            <p className="mt-1.5 text-xs text-fg-3">
              Step {step} of {STEPS.length}
            </p>
          </div>
        </CardBody>
      </Card>

      {/*
        The prototype's "Before you start" card. It belongs here rather than on
        the device check, because the useful moment to learn that headphones
        help is while you are still deciding, not once the microphone is live.
      */}
      <Card tone="subtle">
        <CardBody>
          <h2 className="flex items-center gap-2 text-sm font-semibold">
            <Icon glyph={Mic} size="sm" tone="text-primary" />
            Before you start
          </h2>
          <p className="mt-2 text-sm leading-[1.55] text-fg-2">
            The next screen checks your microphone, speaker and connection.
            Headphones help: the interviewer stops talking when it hears you.
          </p>
        </CardBody>
      </Card>
    </aside>
  );
}

function Options({
  legend,
  children,
}: {
  legend: string;
  children: ReactNode;
}) {
  return (
    <fieldset>
      <legend className="sr-only">{legend}</legend>
      <div className="space-y-2">{children}</div>
    </fieldset>
  );
}

/**
 * One choosable option, ported from `.option-card` in components.css.
 *
 * The radio is visually hidden rather than removed, which is the whole trick:
 * the control is a real radio, so arrow keys move within the group, the group
 * is one tab stop, and the label is its accessible name. What is drawn is the
 * card, and the tick in its corner appears from `:checked` on the input it
 * contains rather than from any state this component holds.
 *
 * The port had the native radio visible beside the text, which is not the
 * prototype's design and is not a small difference: a 13px dot next to a
 * two-line description is a target people miss, where the whole card is a
 * target they cannot.
 *
 * Checked is a border, a ring and a soft fill, and never only a fill. The tick
 * is the redundant signal, which is what keeps the choice visible at increased
 * contrast and in greyscale.
 */
function OptionCard({
  name,
  value,
  checked,
  onChoose,
  title,
  children,
}: {
  name: string;
  value: string;
  checked: boolean;
  onChoose: () => void;
  title: string;
  children?: ReactNode;
}) {
  return (
    <label
      className={[
        "relative block cursor-pointer rounded-lg border bg-surface p-4",
        "transition hover:border-border-strong hover:shadow-sm",
        "has-[:focus-visible]:outline has-[:focus-visible]:outline-2",
        "has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-primary",
        checked
          ? "border-primary bg-primary-soft shadow-sm ring-1 ring-primary"
          : "border-border",
      ].join(" ")}
    >
      <input
        type="radio"
        name={name}
        value={value}
        checked={checked}
        onChange={onChoose}
        // Visually hidden, not `hidden`: a hidden input is not focusable and
        // not reachable by the arrow keys that move within a radio group.
        className="absolute size-px opacity-0"
      />
      <span
        aria-hidden="true"
        className={[
          "absolute top-3 right-3 grid size-5 place-items-center rounded-full border-[1.5px]",
          checked
            ? "border-primary bg-primary text-primary-fg"
            : "border-border-strong bg-surface text-transparent",
        ].join(" ")}
      >
        <Check size={12} strokeWidth={3} />
      </span>
      <span className="block pr-8 text-sm font-semibold">{title}</span>
      {children ? (
        <span className="mt-1 block text-xs leading-[1.45] text-fg-2">
          {children}
        </span>
      ) : null}
    </label>
  );
}

/**
 * Step one: the role every question is drawn from.
 *
 * The search is here because the library grows. Eight roles fit on a screen and
 * forty do not, and a person who knows they want the nursing one should not
 * have to scroll past software engineering to find it. It matches the title,
 * the organisation and the competencies, because those are the words somebody
 * actually searches by: "clinical" finds the nurse, and nobody types a
 * discipline id.
 *
 * It filters what is shown and decides nothing. A chosen role that the search
 * has hidden stays chosen, which is the behaviour a person expects and the
 * opposite of what a filter that also cleared the selection would do.
 */
function RoleStep({
  catalogue,
  selection,
  choose,
}: {
  catalogue: Catalogue;
  selection: Selection;
  choose: (change: Partial<Selection>) => void;
}) {
  const [search, setSearch] = useState("");

  const terms = search.trim().toLowerCase();
  const matches = (role: Catalogue["roles"][number]) =>
    terms === "" ||
    [role.title, role.organisation, ...role.competencies]
      .join(" ")
      .toLowerCase()
      .includes(terms);

  const shown = catalogue.roles.filter(matches);
  const domains = new Set(shown.map((role) => role.discipline));

  return (
    <Options legend="Role">
      <div className="mb-4">
        <label
          className="mb-1.5 block text-sm font-semibold"
          htmlFor="role-search"
        >
          Search the role library
        </label>
        <Input
          id="role-search"
          type="search"
          icon={Search}
          value={search}
          autoComplete="off"
          placeholder="Try nurse, product, finance, teaching…"
          onChange={(event) => setSearch(event.target.value)}
        />
        {/*
          A count rather than a list length: it says what is on offer before
          anybody types, and what a search has narrowed it to afterwards.
          Announced politely, because it changes under a person's hands.
        */}
        <p className="mt-1.5 text-xs text-fg-3" role="status">
          {shown.length} {shown.length === 1 ? "role" : "roles"} across{" "}
          {domains.size} {domains.size === 1 ? "domain" : "domains"}.
        </p>
      </div>

      {shown.length === 0 ? (
        <div className="rounded-lg border border-border bg-surface px-6 py-8 text-center">
          <div className="mx-auto mb-2 grid size-14 place-items-center rounded-lg bg-surface-3 text-fg-3">
            <Icon glyph={SearchX} size="lg" />
          </div>
          <h3 className="text-md font-semibold">No roles match that search</h3>
          <p className="mx-auto mt-1 max-w-[420px] text-sm leading-[1.55] text-fg-2">
            Clear the search to see the whole library. You can also paste the
            job description on a later step, and the questions will be drawn
            from it.
          </p>
          <div className="mt-4">
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => setSearch("")}
            >
              Clear search
            </Button>
          </div>
        </div>
      ) : (
        catalogue.disciplines.map((discipline) => {
          const roles = shown.filter(
            (role) => role.discipline === discipline.id,
          );
          if (roles.length === 0) {
            return null;
          }
          return (
            <div key={discipline.id}>
              <h3 className="mt-3 mb-2 text-2xs font-semibold tracking-wide text-fg-3 uppercase">
                {discipline.name}
              </h3>
              <div className="space-y-2">
                {roles.map((role) => (
                  <OptionCard
                    key={role.id}
                    name="role"
                    value={role.id}
                    checked={selection.role === role.id}
                    onChoose={() => choose({ role: role.id })}
                    title={role.title}
                  >
                    {role.organisation} · {role.competencies.join(", ")}
                  </OptionCard>
                ))}
              </div>
            </div>
          );
        })
      )}
    </Options>
  );
}

function ShapeStep({
  catalogue,
  selection,
  choose,
}: {
  catalogue: Catalogue;
  selection: Selection;
  choose: (change: Partial<Selection>) => void;
}) {
  return (
    <Options legend="Interview shape">
      {shapesFor(catalogue, selection.role).map((shape) => (
        <OptionCard
          key={shape.id}
          name="shape"
          value={shape.id}
          checked={selection.shape === shape.id}
          onChoose={() => choose({ shape: shape.id })}
          title={shape.name}
        >
          {shape.description}
        </OptionCard>
      ))}
    </Options>
  );
}

function PersonaStep({
  catalogue,
  selection,
  choose,
}: {
  catalogue: Catalogue;
  selection: Selection;
  choose: (change: Partial<Selection>) => void;
}) {
  return (
    <div>
      <Options legend="Interviewer">
        {personasFor(catalogue, selection.shape).map((persona) => (
          <OptionCard
            key={persona.id}
            name="persona"
            value={persona.id}
            checked={selection.persona === persona.id}
            onChoose={() => choose({ persona: persona.id })}
            title={`${persona.name} · ${persona.style}`}
          >
            {persona.description} Best for {persona.best_for}.
          </OptionCard>
        ))}
      </Options>
      <p className="mt-3 text-sm text-fg-2">
        A persona is an interview style - pacing, follow-up pressure, silence.
        It is never a judgement about you, and the same rubric and evidence
        standard apply whichever you pick.
      </p>
    </div>
  );
}

function LengthStep({
  catalogue,
  selection,
  choose,
}: {
  catalogue: Catalogue;
  selection: Selection;
  choose: (change: Partial<Selection>) => void;
}) {
  return (
    <Options legend="Length">
      {minutesFor(catalogue, selection.shape).map((minutes) => (
        <OptionCard
          key={minutes}
          name="minutes"
          value={String(minutes)}
          checked={selection.minutes === minutes}
          onChoose={() => choose({ minutes })}
          title={`${minutes} minutes`}
        />
      ))}
    </Options>
  );
}

function ReviewStep({
  catalogue,
  selection,
  consent,
  recording,
  onRecording,
}: {
  catalogue: Catalogue;
  selection: Selection;
  consent: PracticeConsent;
  recording: "audio_and_transcript" | "transcript_only";
  onRecording: (preference: "audio_and_transcript" | "transcript_only") => void;
}) {
  const role = catalogue.roles.find((each) => each.id === selection.role);
  const shape = catalogue.shapes.find((each) => each.id === selection.shape);
  const persona = catalogue.personas.find(
    (each) => each.id === selection.persona,
  );
  return (
    <div className="space-y-6">
      <dl className="space-y-2 text-sm">
        <div className="flex justify-between gap-4">
          <dt className="text-fg-2">Role</dt>
          <dd className="text-right font-semibold">{role?.title}</dd>
        </div>
        <div className="flex justify-between gap-4">
          <dt className="text-fg-2">Shape</dt>
          <dd className="text-right font-semibold">{shape?.name}</dd>
        </div>
        <div className="flex justify-between gap-4">
          <dt className="text-fg-2">Interviewer</dt>
          <dd className="text-right font-semibold">{persona?.name}</dd>
        </div>
        <div className="flex justify-between gap-4">
          <dt className="text-fg-2">Length</dt>
          <dd className="text-right font-semibold">
            {selection.minutes} minutes
          </dd>
        </div>
      </dl>

      <div className="rounded-md border border-info-border bg-info-soft px-4 py-3 text-sm text-info-fg">
        {consent.statements.map((statement) => (
          <p key={statement} className="mt-1 first:mt-0">
            {statement}
          </p>
        ))}
      </div>

      <fieldset className="rounded-md border border-border bg-surface px-4 py-3">
        <legend className="px-1 text-sm font-semibold">{consent.title}</legend>
        <div className="space-y-2">
          <label className="flex cursor-pointer gap-3">
            <input
              type="radio"
              name="recording"
              value="audio_and_transcript"
              checked={recording === "audio_and_transcript"}
              onChange={() => onRecording("audio_and_transcript")}
              className="mt-1"
            />
            <span>
              <span className="block text-sm font-semibold">
                {consent.choices.audio_and_transcript.label}
              </span>
              <span className="block text-sm text-fg-2">
                {consent.choices.audio_and_transcript.explanation}
              </span>
            </span>
          </label>
          <label className="flex cursor-pointer gap-3">
            <input
              type="radio"
              name="recording"
              value="transcript_only"
              checked={recording === "transcript_only"}
              onChange={() => onRecording("transcript_only")}
              className="mt-1"
            />
            <span>
              <span className="block text-sm font-semibold">
                {consent.choices.transcript_only.label}
              </span>
              <span className="block text-sm text-fg-2">
                {consent.choices.transcript_only.explanation}
              </span>
            </span>
          </label>
          {recording === "transcript_only" &&
          consent.choices.transcript_only.forfeits ? (
            <div
              role="status"
              className="rounded-md border border-warning-border bg-warning-soft px-3 py-2 text-sm text-warning-fg"
            >
              <p className="font-semibold">
                You are choosing to lose, for this session:
              </p>
              <ul className="mt-1 list-disc pl-5">
                {consent.choices.transcript_only.forfeits.map((forfeit) => (
                  <li key={forfeit}>{forfeit}</li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>
      </fieldset>
    </div>
  );
}

/**
 * The job this rehearsal is preparing for.
 *
 * Optional, and the copy says so first: most people will skip it, and a step
 * that reads as required would turn a two-minute rehearsal into a form for
 * exactly the people most likely to be short of time.
 *
 * What it does is deliberately narrow and stated plainly. It changes the order
 * the interview reaches for things and never what it covers, so nobody has to
 * wonder whether pasting an advert quietly narrowed their practice. Saying
 * that here is cheaper than the support conversation where somebody asks why
 * they were not asked about something.
 */
function JobStep({
  selection,
  choose,
}: {
  selection: Selection;
  choose: (patch: Partial<Selection>) => void;
}) {
  const description = selection.jobDescription ?? "";
  return (
    <fieldset className="space-y-3">
      <legend className="text-base font-semibold">
        The job you are preparing for
      </legend>
      <p className="text-sm text-fg-2">
        Optional. Paste the advert or description and the interviewer will ask
        about what that job emphasises first. It does not change which
        competencies are covered, so nothing is left out if you skip this or if
        the description does not match.
      </p>
      <label className="block space-y-1">
        <span className="text-sm text-fg-2">Job description</span>
        <textarea
          className="w-full rounded-md border border-border-strong bg-surface p-3 text-sm"
          rows={8}
          value={description}
          maxLength={MAX_JOB_DESCRIPTION}
          placeholder="Paste the advert here, or leave this empty."
          onChange={(event) => choose({ jobDescription: event.target.value })}
        />
      </label>
      <p className="text-2xs text-fg-3">
        Kept with this session so the interview stays explicable later. It is
        never shown to anybody else.
      </p>
      <RequirementsChoice selection={selection} choose={choose} />
    </fieldset>
  );
}

/**
 * The personal requirements this session should look for (PRG-06).
 *
 * Beside the job description because both are things the candidate brings
 * to a session rather than parts of the plan. Only active requirements are
 * offered, each with the criteria it resolved to, so the choice is made
 * knowing what the session will look for. A requirement read that fails
 * does not stop the interview: it is an addition, and the interview without
 * it is the one the plan describes.
 */
function RequirementsChoice({
  selection,
  choose,
}: {
  selection: Selection;
  choose: (patch: Partial<Selection>) => void;
}) {
  const requirements = useQuery({
    queryKey: ["requirements"],
    queryFn: listRequirements,
  });
  const chosen = selection.requirementIds ?? [];
  const active = (requirements.data ?? []).filter(
    (requirement) => requirement.status === "active",
  );
  const toggle = (id: string) =>
    choose({
      requirementIds: chosen.includes(id)
        ? chosen.filter((one) => one !== id)
        : [...chosen, id],
    });

  return (
    <fieldset className="mt-6 space-y-3">
      <legend className="text-base font-semibold">
        What this session should look for
      </legend>
      <p className="text-sm text-fg-2">
        Choose up to {MAX_REQUIREMENTS} of your own requirements, and the
        results will say whether this session showed them. Leave them all
        unchosen for an ordinary interview.
      </p>
      {requirements.isPending ? (
        <p className="text-sm text-fg-3">Loading your requirements…</p>
      ) : requirements.error ? (
        <p className="text-sm text-fg-3">
          Your requirements could not be loaded. The interview works without
          them.
        </p>
      ) : active.length === 0 ? (
        <p className="text-sm text-fg-3">
          You have no active requirements.{" "}
          <a className="font-semibold text-primary underline" href="/goals">
            Write one on your goals page
          </a>
          .
        </p>
      ) : (
        <ul className="space-y-2">
          {active.map((requirement) => {
            const selected = chosen.includes(requirement.id);
            const full = !selected && chosen.length >= MAX_REQUIREMENTS;
            return (
              <li key={requirement.id}>
                <label className="flex items-start gap-3 rounded-md border border-border p-3">
                  <input
                    type="checkbox"
                    className="mt-1"
                    checked={selected}
                    disabled={full}
                    onChange={() => toggle(requirement.id)}
                    aria-describedby={`criteria-${requirement.id}`}
                  />
                  <span className="space-y-1">
                    <span className="block text-sm font-semibold">
                      {requirement.intent}
                    </span>
                    <span
                      id={`criteria-${requirement.id}`}
                      className="block text-xs text-fg-2"
                    >
                      {requirement.criteria
                        .map((criterion) => criterion.statement)
                        .join(" ")}
                    </span>
                  </span>
                </label>
              </li>
            );
          })}
        </ul>
      )}
    </fieldset>
  );
}
