"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { NotebookPen, Plus } from "lucide-react";
import { useState } from "react";

import { ApiError } from "@/lib/api/client";
import { Badge, Banner, Button, Field } from "@/shared/components";

import {
  createExample,
  deleteExample,
  listCompetencies,
  listExamples,
  updateExample,
  type EvidenceExample,
  type EvidenceExampleInput,
} from "./evidence";

/**
 * The private practice evidence bank (PRO-05), ported from the evidence
 * bank card on screens/candidate-profile.html.
 *
 * Three departures, each recorded under WEB-06. The add and edit form
 * opens in place rather than in a dialog, because the shared components
 * have no dialog yet and a hand-rolled one is where focus handling goes
 * wrong. "Practise this" is not ported, because the wizard takes no focus
 * parameter to honour it. And the draft banner's "your readiness is held
 * back by having two examples instead of six" is not ported, because it is
 * false here: readiness is read from evaluated sessions and never from
 * this bank, which is exactly what the banner above the list promises.
 *
 * The deletion sentence is PRO-05's third box. It says what deleting
 * changes, and the honest answer is nothing but the example.
 */
export function EvidenceBankSection() {
  const client = useQueryClient();
  const examples = useQuery({
    queryKey: ["evidence-bank"],
    queryFn: listExamples,
  });
  // null: no form open. "new": the add form. Otherwise the example being edited.
  const [editing, setEditing] = useState<EvidenceExample | "new" | null>(null);

  const refresh = () =>
    client.invalidateQueries({ queryKey: ["evidence-bank"] });
  const remove = useMutation({
    mutationFn: (id: string) => deleteExample(id),
    onSuccess: () => void refresh(),
  });

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <p className="max-w-[640px] text-sm leading-[1.5] text-fg-2">
          Your own written-up examples in Situation, Task, Action, Result form.
          Private practice notes: nobody else reads them.
        </p>
        {editing === null && (
          <Button
            variant="secondary"
            size="sm"
            onClick={() => setEditing("new")}
          >
            <Plus aria-hidden="true" className="size-4" />
            Add example
          </Button>
        )}
      </div>

      <Banner tone="info">
        <span className="flex gap-2">
          <NotebookPen aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
          <span>
            These are <strong>notes you wrote, not scores we gave you</strong>.
            Prepeet never sends them to an employer and never quotes them in an
            evaluation. They exist so you can rehearse a specific example
            instead of improvising one.
          </span>
        </span>
      </Banner>

      {editing !== null && (
        <ExampleForm
          existing={editing === "new" ? null : editing}
          onDone={() => {
            setEditing(null);
            void refresh();
          }}
          onCancel={() => setEditing(null)}
        />
      )}

      {examples.isPending ? (
        <p className="text-sm text-fg-3">Loading your examples…</p>
      ) : examples.error ? (
        <p className="text-sm text-fg-3">
          Your examples could not be loaded. They are stored and unchanged; only
          this view failed.
        </p>
      ) : examples.data.length === 0 ? (
        <p className="text-sm text-fg-2">
          No examples yet. Write up one you would like to be able to tell well.
        </p>
      ) : (
        <ul className="space-y-2">
          {examples.data.map((example) => (
            <li key={example.id}>
              <ExampleItem
                example={example}
                onEdit={() => setEditing(example)}
                onDelete={() => remove.mutate(example.id)}
              />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

const parts = [
  { key: "situation", label: "Situation" },
  { key: "task", label: "Task" },
  { key: "action", label: "Action" },
  { key: "result", label: "Result" },
] as const;

function ExampleItem({
  example,
  onEdit,
  onDelete,
}: {
  example: EvidenceExample;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const [confirming, setConfirming] = useState(false);
  return (
    <details
      className="rounded-lg border border-border bg-surface"
      data-testid={`example-${example.id}`}
    >
      <summary className="flex cursor-pointer flex-wrap items-center gap-2.5 p-4">
        <span className="font-semibold">{example.title}</span>
        {example.competency && (
          <Badge tone="primary">{example.competency}</Badge>
        )}
        <span className="text-xs text-fg-3">
          {example.draft
            ? `Draft · started ${day(example.created_at)}`
            : `Updated ${day(example.updated_at)}`}
        </span>
      </summary>
      <div className="border-t border-border p-4">
        <dl className="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-[8rem_1fr]">
          {parts.map((part) => (
            <div key={part.key} className="contents">
              <dt className="font-semibold text-fg-2">{part.label}</dt>
              <dd>
                {example[part.key] ? (
                  example[part.key]
                ) : (
                  <em className="text-fg-3">Not written up yet.</em>
                )}
              </dd>
            </div>
          ))}
        </dl>

        <div className="mt-4 flex flex-wrap gap-2">
          <Button
            size="sm"
            variant={example.draft ? "primary" : "secondary"}
            onClick={onEdit}
          >
            {example.draft ? "Finish this example" : "Edit"}
          </Button>
          {!confirming && (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => setConfirming(true)}
            >
              Delete
            </Button>
          )}
        </div>

        {confirming && (
          <div className="mt-3 space-y-2 rounded-md border border-border p-3">
            <p className="text-sm">
              Deleting removes this example and nothing else. Your results,
              readiness, goals and progress stay exactly as they are, because
              none of them reads your evidence bank.
            </p>
            <div className="flex gap-2">
              <Button size="sm" variant="secondary" onClick={onDelete}>
                Delete this example
              </Button>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => setConfirming(false)}
              >
                Keep it
              </Button>
            </div>
          </div>
        )}
      </div>
    </details>
  );
}

/** The prototype's "Add a STAR example" form, opened in place. */
function ExampleForm({
  existing,
  onDone,
  onCancel,
}: {
  existing: EvidenceExample | null;
  onDone: () => void;
  onCancel: () => void;
}) {
  const [draft, setDraft] = useState<Required<EvidenceExampleInput>>({
    title: existing?.title ?? "",
    competency: existing?.competency ?? "",
    situation: existing?.situation ?? "",
    task: existing?.task ?? "",
    action: existing?.action ?? "",
    result: existing?.result ?? "",
  });
  const [refusal, setRefusal] = useState<string | null>(null);
  const competencies = useQuery({
    queryKey: ["catalog-competencies"],
    queryFn: listCompetencies,
  });
  const save = useMutation({
    mutationFn: (input: EvidenceExampleInput) =>
      existing ? updateExample(existing.id, input) : createExample(input),
    onSuccess: onDone,
    onError: (error: unknown) =>
      setRefusal(
        error instanceof ApiError && error.message
          ? error.message
          : "That example was not saved. Nothing you typed is lost; try again.",
      ),
  });

  const set =
    (key: keyof EvidenceExampleInput) =>
    (event: { target: { value: string } }) =>
      setDraft({ ...draft, [key]: event.target.value });
  const area =
    "w-full rounded-md border border-border-strong bg-surface p-3 text-sm";

  return (
    <form
      className="rounded-lg border border-border bg-surface p-5"
      aria-label={existing ? "Edit example" : "Add a STAR example"}
      onSubmit={(event) => {
        event.preventDefault();
        if (draft.title.trim() !== "") {
          save.mutate(draft);
        }
      }}
    >
      <h3 className="text-base font-semibold">
        {existing ? "Edit example" : "Add a STAR example"}
      </h3>
      <p className="mb-4 mt-1 text-xs text-fg-3">
        Private to you. Never sent to an employer, never quoted in an
        evaluation.
      </p>
      <div className="grid gap-x-4 sm:grid-cols-2">
        <Field label="Short title" name="title">
          {(props) => (
            <input
              {...props}
              className={area}
              maxLength={120}
              required
              placeholder="For example: Duplicate orders at Northgate"
              value={draft.title}
              onChange={set("title")}
            />
          )}
        </Field>
        <Field label="Competency this evidences" name="competency">
          {(props) => (
            <select
              {...props}
              className={area}
              value={draft.competency}
              onChange={set("competency")}
            >
              <option value="">Not filed under one</option>
              {/* An example filed under a competency the catalogue has
                  since dropped keeps its label rather than losing it. */}
              {draft.competency !== "" &&
                !(competencies.data ?? []).includes(draft.competency) && (
                  <option value={draft.competency}>{draft.competency}</option>
                )}
              {(competencies.data ?? []).map((name) => (
                <option key={name} value={name}>
                  {name}
                </option>
              ))}
            </select>
          )}
        </Field>
      </div>
      <Field label="Situation" name="situation">
        {(props) => (
          <textarea
            {...props}
            className={area}
            rows={2}
            maxLength={2000}
            placeholder="What was going on, and why did it matter?"
            value={draft.situation}
            onChange={set("situation")}
          />
        )}
      </Field>
      <Field label="Task" name="task">
        {(props) => (
          <textarea
            {...props}
            className={area}
            rows={2}
            maxLength={2000}
            placeholder="What were you specifically responsible for?"
            value={draft.task}
            onChange={set("task")}
          />
        )}
      </Field>
      <Field
        label="Action"
        name="action"
        hint="This is the section interviewers press on hardest. Say how you knew what to do, not only what you did."
      >
        {(props) => (
          <textarea
            {...props}
            className={area}
            rows={3}
            maxLength={2000}
            placeholder="What did you personally do? Use “I”, not “we”."
            value={draft.action}
            onChange={set("action")}
          />
        )}
      </Field>
      <Field label="Result" name="result">
        {(props) => (
          <textarea
            {...props}
            className={area}
            rows={2}
            maxLength={2000}
            placeholder="What changed? A number is better than an adjective."
            value={draft.result}
            onChange={set("result")}
          />
        )}
      </Field>

      {refusal && (
        <p
          role="alert"
          className="mb-3 rounded-md border border-border bg-surface-2 px-3 py-2 text-sm"
        >
          {refusal}
        </p>
      )}
      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending}>
          Save example
        </Button>
        <Button type="button" variant="secondary" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  );
}

/** A day as the prototype writes it: "14 August". */
function day(iso: string): string {
  return new Date(iso).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "long",
    timeZone: "UTC",
  });
}
