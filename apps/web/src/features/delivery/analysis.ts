import type { components } from "@contracts";

/**
 * The analysis document's shape, as the calculators serve it.
 *
 * The contract types the document as an open object because its shape is
 * the calculator's (named in calculation_version); this is the reading
 * side's declaration of what articulation-features-v1 and its profile and
 * coaching put there, with every field optional so an older or newer
 * document renders what it has rather than crashing.
 */

export interface TurnFeatures {
  sequence: number;
  words: number;
  duration_ms: number;
  words_per_minute: number;
  pause_count: number;
  long_pause_count: number;
  max_pause_ms: number;
  filler_count: number;
  fillers_per_100_words: number;
  restart_count: number;
  repeated_phrase_count: number;
  transcript_confidence: number;
  status: string;
  warnings: string[];
}

export interface Dimension {
  level: string;
  evidence_sequences: number[];
  reason: string;
}

export interface Priority {
  dimension: string;
  level: string;
  listener_impact: string;
  action: string;
  evidence_sequences: number[];
  drill: string;
}

export interface ShapePart {
  slot: string;
  kind: "quote" | "placeholder";
  text: string;
  sequence: number | null;
}

export interface Analysis {
  assessability?: {
    status?: string;
    warnings?: string[];
    note?: string;
    transcript_confidence?: number;
  };
  metrics?: {
    words?: number;
    words_per_minute?: number;
    fillers_per_100_words?: number;
    long_pause_count?: number;
  };
  turns?: TurnFeatures[];
  profile?: {
    profile_version?: string;
    dimensions?: Record<string, Dimension>;
  };
  coaching?:
    | {
        coaching_version?: string;
        priorities?: Priority[];
        suggested_shape?: ShapePart[];
      }
    | { available: false; note: string };
}

/**
 * A drill, as the catalogue serves it.
 *
 * The list used to be a constant here, which made adding a drill a
 * deployment and left the coaching free to name a key nobody had written.
 * It is content now: `GET /catalog/drills`, validated where the catalogue
 * is validated.
 */
export type Drill = components["schemas"]["Drill"];

/** mm:ss on the session's own clock. */
export function clock(ms: number): string {
  const total = Math.floor(ms / 1000);
  return `${String(Math.floor(total / 60)).padStart(2, "0")}:${String(total % 60).padStart(2, "0")}`;
}

/** A human title from a snake_case dimension or drill key. */
export function titleOf(key: string): string {
  const words = key.replaceAll("_", " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** The text summary a pace chart owes its reader (WEB-04, A11Y). */
export function paceSummary(turns: TurnFeatures[]): string {
  const measured = turns.filter((t) => t.status === "assessable");
  if (measured.length === 0) {
    return "No answer was long enough to measure a speaking rate.";
  }
  const rates = measured.map((t) => t.words_per_minute);
  const fastest = measured.reduce((a, b) =>
    a.words_per_minute >= b.words_per_minute ? a : b,
  );
  const pauses = measured.reduce((n, t) => n + t.long_pause_count, 0);
  return `You spoke between ${Math.min(...rates)} and ${Math.max(...rates)} words per minute across ${measured.length} measured answer${measured.length === 1 ? "" : "s"}. The answer at turn ${fastest.sequence} was the fastest. ${pauses} pause${pauses === 1 ? "" : "s"} of 700 ms or more were counted in total.`;
}
