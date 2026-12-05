"use client";

import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useRef } from "react";

import { listDrills } from "@/lib/api/goals";
import { getRecording } from "@/lib/api/recording";
import { RecordingPlayer } from "@/shared/components/RecordingPlayer";
import type { RecordingView } from "@/lib/api/recording";
import { ApiError } from "@/lib/api/client";
import {
  DelayedState,
  ErrorState,
  EmptyState,
  LoadingSurface,
  SkeletonBlock,
  SkeletonText,
} from "@/shared/states";

import { type Drill, type Analysis } from "./analysis";
import { Button } from "@/shared/components";
import {
  getBaseline,
  getDelivery,
  getInterview,
  getTranscript,
  type DeliveryBaseline,
  type DeliveryView,
} from "./api";
import {
  Comparison,
  DimensionsSection,
  DrillsSection,
  MeasuredSection,
  PaceSection,
  PrioritiesSection,
  TranscriptSection,
  useInsightVerdicts,
} from "./DeliverySections";

/**
 * The delivery screen - ART-05, from the prototype's
 * candidate-session-articulation screen, with the deviations the ticket
 * records: no audio player yet (the recording is not served, so every
 * observation jumps to its transcript moment instead, keyboard included);
 * no personal ranges yet (ART-07 draws a baseline only after enough
 * sessions, and the copy says so rather than showing a target). Every
 * number is the calculator's, named on screen; nothing here adds the ten
 * dimensions up.
 */
export function DeliveryScreen({ sessionId }: { sessionId: string }) {
  const delivery = useQuery({
    queryKey: ["delivery", sessionId],
    queryFn: () => getDelivery(sessionId),
    retry: false,
    // Only while it is genuinely still running. A terminal outcome answers
    // with its own code, and polling one of those is traffic that can never
    // change its own answer.
    refetchInterval: (query) =>
      query.state.error instanceof ApiError &&
      query.state.error.code === "DELIVERY_NOT_READY"
        ? 5000
        : false,
  });
  const transcript = useQuery({
    queryKey: ["transcript", sessionId],
    queryFn: () => getTranscript(sessionId),
  });
  // The baseline is a convenience beside the numbers: its failure never
  // hides the session's own measurements.
  const baseline = useQuery({
    queryKey: ["delivery-baseline"],
    queryFn: getBaseline,
    retry: false,
  });
  // A retake compares itself with the original: the session says whether
  // it is one, and the original's own analysis supplies the other side.
  const session = useQuery({
    queryKey: ["interview", sessionId],
    queryFn: () => getInterview(sessionId),
  });
  const originalId = session.data?.redo_of?.session_id;
  const original = useQuery({
    queryKey: ["delivery", originalId],
    queryFn: () => getDelivery(originalId as string),
    enabled: Boolean(originalId),
    retry: false,
  });
  // The recording, as its own read and its own failure: a link that did
  // not presign must not take the measurements down with it. Not cached,
  // because the links expire.
  const recording = useQuery({
    queryKey: ["recording", sessionId],
    queryFn: () => getRecording(sessionId),
    retry: false,
    gcTime: 0,
  });
  // The drills are catalogue content rather than a constant in this file,
  // so adding one is a content change. Their failure never hides the
  // measurements: an empty list renders as no drills, not as no page.
  const drills = useQuery({
    queryKey: ["drills"],
    queryFn: listDrills,
    retry: false,
  });

  if (delivery.isPending || transcript.isPending) {
    return (
      <LoadingSurface label="Loading the delivery analysis">
        <SkeletonBlock className="h-[120px]" />
        <SkeletonText />
        <SkeletonBlock className="h-[240px]" />
      </LoadingSurface>
    );
  }
  if (
    delivery.error instanceof ApiError &&
    delivery.error.code === "DELIVERY_NOT_READY"
  ) {
    return (
      <DelayedState what="Delivery is still being measured">
        <p>
          It runs beside the evaluation and never delays it. This page checks
          again on its own.
        </p>
      </DelayedState>
    );
  }
  {
    /*
      A delivery that will never arrive says so and stops.
      
      Both of these used to be answered as "not ready", so the page said
      measurement was still running forever and polled every five seconds for
      as long as it was open. The reason was recorded and the candidate was
      never shown it.
      
      Neither is a result about them, and both say so: an omission is a
      decision about the session, and a failure is something that went wrong on
      our side with the evaluation untouched.
    */
  }
  if (
    delivery.error instanceof ApiError &&
    (delivery.error.code === "DELIVERY_OMITTED" ||
      delivery.error.code === "DELIVERY_FAILED")
  ) {
    return (
      <EmptyState
        title={
          delivery.error.code === "DELIVERY_OMITTED"
            ? "Delivery was not measured for this session"
            : "Delivery could not be measured for this session"
        }
        action={
          <Link className="underline" href={`/session/${sessionId}/results`}>
            Back to your results
          </Link>
        }
      >
        <p>{delivery.error.message}</p>
        <p className="mt-2">
          Your results and coaching are unaffected, and a new practice session
          is measured as usual.
        </p>
      </EmptyState>
    );
  }
  if (delivery.error || transcript.error) {
    const failure =
      delivery.error instanceof ApiError
        ? delivery.error
        : transcript.error instanceof ApiError
          ? transcript.error
          : undefined;
    return (
      <ErrorState
        what="The delivery analysis could not be loaded"
        safe="Your evaluation and coaching are stored and unaffected; only this delivery view failed to load."
        action={
          <Button
            variant="secondary"
            size="sm"
            onClick={() => void delivery.refetch()}
          >
            Try again
          </Button>
        }
        reference={failure?.requestId ?? "no request id"}
      />
    );
  }

  return (
    <DeliveryBody
      sessionId={sessionId}
      delivery={delivery.data}
      baseline={baseline.data}
      segments={transcript.data.segments.filter((s) => !s.superseded)}
      redoOf={session.data?.redo_of}
      original={original.data}
      recording={recording.data}
      drills={drills.data ?? []}
    />
  );
}

function DeliveryBody({
  sessionId,
  delivery,
  baseline,
  segments,
  redoOf,
  original,
  recording,
  drills: catalogued,
}: {
  sessionId: string;
  delivery: DeliveryView;
  baseline: DeliveryBaseline | undefined;
  segments: {
    sequence: number;
    speaker: string;
    text: string;
    start_ms: number;
  }[];
  redoOf?: { session_id: string; sequence: number; question: string };
  original?: DeliveryView;
  recording?: RecordingView;
  drills: Drill[];
}) {
  const analysis = delivery.analysis as Analysis;
  const turns = analysis.turns ?? [];
  const dimensions = analysis.profile?.dimensions ?? {};
  const coaching =
    analysis.coaching && !("available" in analysis.coaching)
      ? analysis.coaching
      : undefined;
  const { given, record } = useInsightVerdicts(sessionId, delivery);

  const withheld =
    analysis.coaching && "available" in analysis.coaching
      ? analysis.coaching.note
      : undefined;
  const segmentRefs = useRef(new Map<number, HTMLDivElement>());
  // The player's seek, once there is audio to seek. ART-05's open box is
  // this: every observation already jumps to its moment in the transcript,
  // and now moves the recording to the same moment.
  const seekTo = useRef<((ms: number) => void) | null>(null);
  const jumpTo = (sequence: number) => {
    const target = segmentRefs.current.get(sequence);
    if (target) {
      target.scrollIntoView?.({ block: "center" });
      target.focus();
    }
    const segment = segments.find((one) => one.sequence === sequence);
    if (segment && seekTo.current) {
      seekTo.current(segment.start_ms);
    }
  };
  // Which drill each priority selected, so a selected drill can say which
  // observation chose it rather than appearing at the top for no stated
  // reason. PRC-04's first box is exactly this traceability.
  const chosenBy = new Map(
    (coaching?.priorities ?? []).map((priority) => [priority.drill, priority]),
  );
  const drills = [...catalogued].sort(
    (a, b) => Number(chosenBy.has(b.id)) - Number(chosenBy.has(a.id)),
  );

  return (
    <div className="space-y-6">
      {redoOf && (
        <Comparison redoOf={redoOf} redo={analysis} original={original} />
      )}
      {delivery.status === "not_assessable" && (
        <section
          role="status"
          aria-label="Delivery status"
          className="rounded-lg border border-border bg-surface p-5"
        >
          <h2 className="text-lg font-semibold">Delivery was not assessable</h2>
          <p className="mt-2 text-sm text-fg-2">{delivery.note}</p>
          {delivery.warnings.length > 0 && (
            <p className="mt-2 font-mono text-xs text-fg-3">
              {delivery.warnings.join(" · ")}
            </p>
          )}
        </section>
      )}

      <section
        aria-labelledby="replay-heading"
        className="rounded-lg border border-border bg-surface p-5"
      >
        <h2 id="replay-heading" className="text-lg font-semibold">
          Listen back
        </h2>
        <p className="mt-1 mb-3 text-sm text-fg-2">
          Every timestamp below moves the transcript and the recording to the
          same moment, so an observation can be heard rather than only read.
        </p>
        {recording ? (
          <RecordingPlayer
            recording={recording}
            onReady={(seek) => {
              seekTo.current = seek;
            }}
          />
        ) : (
          <p className="text-sm text-fg-2" data-testid="recording-unloaded">
            The recording could not be loaded. Your measurements and coaching
            are complete and unaffected.
          </p>
        )}
      </section>

      <MeasuredSection
        delivery={delivery}
        analysis={analysis}
        baseline={baseline}
      />

      <PaceSection turns={turns} />

      <DimensionsSection
        dimensions={dimensions}
        segments={segments}
        onJump={jumpTo}
      />

      <PrioritiesSection
        withheld={withheld}
        coaching={coaching}
        segments={segments}
        onJump={jumpTo}
        given={given}
        onVerdict={record}
      />

      <section
        aria-labelledby="replay-heading"
        className="rounded-lg border border-border bg-surface p-5"
      >
        <h2 id="replay-heading" className="text-lg font-semibold">
          Hear the moment
        </h2>
        <p className="mt-2 text-sm text-fg-2">
          Audio playback is not available yet: the recording is stored but not
          yet served. Every timestamp on this page jumps to the same moment in
          the transcript, and will play the recording when it arrives.
        </p>
      </section>

      <DrillsSection
        drills={drills}
        chosenBy={chosenBy}
        segments={segments}
        onJump={jumpTo}
        given={given}
        onVerdict={record}
      />

      <TranscriptSection
        sessionId={sessionId}
        segments={segments}
        segmentRefs={segmentRefs}
      />
    </div>
  );
}
