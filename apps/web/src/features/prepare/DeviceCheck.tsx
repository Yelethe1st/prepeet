import type { ReactNode, Ref } from "react";

import { Button } from "@/shared/components";

import type { CheckRunners } from "./checks";
import type { CheckStatus, Checks } from "./gate";

/**
 * The device check, shared by the practice and screening prepare screens.
 *
 * Controlled: the screen owns the statuses because the screen's start gate
 * reads them, and a check that kept its own state would let the gate and
 * the rows disagree about whether the microphone passed. The runners are
 * injected so tests fake the hardware and test the behaviour around it.
 */
export function DeviceCheck({
  checks,
  onCheck,
  runners,
  micButton,
}: {
  checks: Checks;
  onCheck: (check: keyof Checks, status: CheckStatus) => void;
  runners: CheckRunners;
  micButton?: Ref<HTMLButtonElement>;
}) {
  const setCheck = onCheck;
  const runMic = async () => {
    setCheck("mic", "testing");
    setCheck("mic", await runners.mic());
  };
  const runSpeaker = async () => {
    setCheck("speaker", "testing");
    await runners.speaker();
    setCheck("speaker", "confirm");
  };
  const runNet = async () => {
    setCheck("net", "testing");
    setCheck("net", await runners.net());
  };
  const passed = Object.values(checks).filter(
    (status) => status === "pass",
  ).length;

  return (
    <Card heading="Device check">
      <p className="text-sm text-fg-2">
        The microphone check must pass before you can start. The rest are
        strongly recommended.
      </p>
      <ul className="mt-3 space-y-2">
        <CheckRow
          label="Microphone"
          requirement="Required"
          status={checks.mic}
          statusWords={{
            pending: "Not tested yet",
            testing: "Listening. Say a sentence out loud.",
            pass: "We heard you clearly.",
            fail: "No audio arrived. Check the browser's microphone permission, then re-test.",
          }}
          action={
            <Button
              ref={micButton}
              type="button"
              size="sm"
              variant="secondary"
              onClick={() => void runMic()}
              busy={checks.mic === "testing"}
            >
              Test microphone
            </Button>
          }
        />
        <CheckRow
          label="Speaker"
          requirement="Recommended"
          status={checks.speaker}
          statusWords={{
            pending: "Not tested yet",
            testing: "Playing a tone.",
            confirm: "Did you hear the tone?",
            pass: "You heard the tone.",
            fail: "Check your output device, then re-test.",
          }}
          action={
            checks.speaker === "confirm" ? (
              <span className="flex gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  onClick={() => setCheck("speaker", "pass")}
                >
                  I heard it
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  onClick={() => setCheck("speaker", "fail")}
                >
                  I heard nothing
                </Button>
              </span>
            ) : (
              <Button
                type="button"
                size="sm"
                variant="secondary"
                onClick={() => void runSpeaker()}
                busy={checks.speaker === "testing"}
              >
                Test speaker
              </Button>
            )
          }
        />
        <CheckRow
          label="Connection"
          requirement="Recommended"
          status={checks.net}
          statusWords={{
            pending: "Not tested yet",
            testing: "Measuring.",
            pass: "Fast enough for live audio.",
            fail: "Slow right now. The interview still works; expect delays.",
          }}
          action={
            <Button
              type="button"
              size="sm"
              variant="secondary"
              onClick={() => void runNet()}
              busy={checks.net === "testing"}
            >
              Test connection
            </Button>
          }
        />
        <CheckRow
          label="Browser"
          requirement="Required"
          status={checks.browser}
          statusWords={{
            pending: "Checking.",
            pass: "This browser can run the interview.",
            fail: "This browser cannot capture audio. Open this page in a current Chrome, Edge, Firefox or Safari.",
          }}
          action={
            <Button
              type="button"
              size="sm"
              variant="secondary"
              onClick={() => setCheck("browser", runners.browser())}
            >
              Re-check
            </Button>
          }
        />
      </ul>
      <p role="status" aria-live="polite" className="mt-3 text-sm text-fg-2">
        {passed} of 4 checks passed.
      </p>
    </Card>
  );
}

function Card({ heading, children }: { heading: string; children: ReactNode }) {
  return (
    <section
      aria-label={heading}
      className="rounded-md border border-border bg-surface px-4 py-4"
    >
      <h2 className="text-base font-semibold">{heading}</h2>
      <div className="mt-2">{children}</div>
    </section>
  );
}

function CheckRow({
  label,
  requirement,
  status,
  statusWords,
  action,
}: {
  label: string;
  requirement: string;
  status: CheckStatus;
  statusWords: Partial<Record<CheckStatus, string>>;
  action: ReactNode;
}) {
  return (
    <li
      className={`rounded-md border px-3 py-2 ${
        status === "pass"
          ? "border-success-border"
          : status === "fail"
            ? "border-danger-border"
            : "border-border"
      }`}
    >
      <div className="flex flex-wrap items-center gap-3">
        <span className="flex-1">
          <span className="block text-sm font-semibold">
            {label}{" "}
            <span className="font-normal text-fg-3">· {requirement}</span>
          </span>
          <span className="block text-sm text-fg-2">{statusWords[status]}</span>
        </span>
        {action}
      </div>
    </li>
  );
}
