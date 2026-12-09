# The real-stack latency harness

ICT-21's one shared measurement, taken the same way for both arms: the end of
the candidate's speech to the first audible interviewer frame, read in the
browser from the local microphone and the interviewer's remote audio. It is
also RTC-01's first box for Chromium: a real browser joining a real room.

It is not part of CI and is never a gate. It runs one real interview against
LiveKit, the agent and the platform, spends vendor minutes, and takes as long
as the interview does.

## What it does

1. Signs in as a prepared person and creates a practice session through the
   API, choosing the interview from the catalogue (see below).
2. Opens the real prepare screen, passes its microphone check with a clip,
   gives the required consent and presses start.
3. Plays a scripted candidate into the room. Each answer clip starts only
   after the interviewer has been quiet for two seconds, so it never answers
   half a question. It stops when the clips run out, when the interview ends,
   or after two answers in a row get no reply.
4. Ends the interview if it is still running and writes one JSON file per
   session to `latency-results/`: the session id, what was sat, turn counts and
   the probe's report. No words, the clips' or the interviewer's, are kept.

The microphone is scripted rather than Chromium's fake capture file, because
that file loops on a fixed clock and talks over long questions. Only
`getUserMedia` is replaced; everything after it is the product's own path.

Which arm a session ran on is not in the file. The server assigns the arm and
the study records it, so the findings join the two on the session id.

## Running it

Once:

```sh
make latency-clips          # macOS: generates the candidate's voice with say
```

The harness signs in as an existing, verified account. For the native arm, that
account must be enrolled by an operator (`opsctl study enrol`) and the stack must
run a native engine; enrolled sessions alternate arms on their own.

Each run:

```sh
NEXT_PUBLIC_LATENCY_PROBE=true make dev     # the stack, serving a harness build
PREPEET_HARNESS_EMAIL=... PREPEET_HARNESS_PASSWORD=... make latency-harness
```

The web must be the stack's own on port 3000. The API refuses an unsafe request
whose Origin is any other web, so the harness cannot serve a build of its own.
If the web was not started with the flag, the spec stops and says so.

| Variable                                                 | Meaning                                                                                                                                                              |
| -------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `PREPEET_HARNESS_EMAIL`, `PREPEET_HARNESS_PASSWORD`      | The account it signs in as. Required.                                                                                                                                |
| `PREPEET_HARNESS_ROLE`, `_SHAPE`, `_PERSONA`, `_MINUTES` | What to sit. Unset means the first role, its first shape, a persona that runs it, and the shortest length. Set them for a study so both arms sit the same interview. |
| `PREPEET_HARNESS_LABEL`                                  | A free label written into the result, such as a participant code.                                                                                                    |
| `PREPEET_LATENCY_CLIPS`                                  | A folder of WAV clips instead of the generated ones: `check.wav` plus answers that sort into play order.                                                             |
| `PREPEET_LATENCY_OUT`                                    | Where results go. Defaults to `apps/web/latency-results`.                                                                                                            |
| `PREPEET_WEB_URL`                                        | The web to drive. Defaults to `http://localhost:3000`.                                                                                                               |

## Watching a recovery

ADR-0030's recovery only follows two refusals in a row, which a model told why
it was refused rarely earns, so a run that shows one is otherwise luck. The API
has a local-only drill for it:

```sh
PREPEET_LOCAL_REFUSAL_DRILL=2 make dev-api   # admit two model questions per session, refuse the next two
```

In each session the first N of the model's questions are judged as normal, and
the two after them are refused with `LOCAL_REFUSAL_DRILL` whatever the validator
said. The agent reconsiders, is refused again, and proposes the plan's question on
the route `interviewer-recovery`, which the drill never touches. Disclosures,
waiting and ending are never refused, and it happens once per session.

Any environment but `local` refuses to start with the variable set. The API logs
`local_refusal_drill` beside its address, so a drilled run is never read as a
model misbehaving. After sealing, `interview.loop_metrics.refusal_recovery` counts
the recovery.

## Checking the instrument without a stack

`scripted-mic.spec.ts` needs no stack: it proves in a real Chromium that a clip
reaches a `getUserMedia` stream loudly enough for the device check and the probe,
and that the microphone is silent between clips. Run it after changing the
microphone:

```sh
cd apps/web && pnpm test:latency scripted-mic
```

## Limits

- The clips are synthetic speech, the same for both arms, so the comparison is
  between interviewers rather than candidates. It is not a person's pacing.
- With no echo path, the talk-over guard never fires here; a person on
  speakers is a harder case.
- The probe's own limits apply: the output device's buffer is not counted, and
  resolution is about 20ms.
