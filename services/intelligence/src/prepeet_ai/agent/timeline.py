"""The platform timeline client: the agent writing the transcript it heard.

Speaks the internal ingest surface (ADR-0019): a service bearer token, the
session and the candidate identity from the room, and events without
sequences, because the server assigns them.

The calls on a turn's path (posting events, proposing, reporting speech,
ending) share one kept-alive aiohttp session per conversation (ICT-17,
ADR-0023): a fresh connection per call was a TCP handshake on every step of
every reply. The startup reads (brief, context) stay on the standard library,
because they run once or as a fallback and need no session.
"""

from __future__ import annotations

import asyncio
import json
import urllib.error
import urllib.request
from dataclasses import dataclass
from typing import Any

import aiohttp


class TimelineRefusedError(Exception):
    """The platform refused the batch: status and body for the log."""

    def __init__(self, status: int, body: str) -> None:
        """Record what the platform answered."""
        super().__init__(f"timeline answered {status}: {body}")
        self.status = status
        self.body = body


@dataclass(frozen=True)
class TimelineTarget:
    """Where and as whom the agent writes.

    Deliberately without a mode. The agent observes a room and the
    participant in it, and nothing else; the session's mode and the tenant
    that owns it are the server's to resolve. When this carried a mode it
    defaulted to practice and was never set, so a tenant's screening
    conversation was written under the candidate's own authority.
    """

    api_url: str
    service_token: str
    session_id: str
    candidate_id: str


class PlatformTimeline:
    """POSTs event batches to the internal ingest surface."""

    def __init__(self, target: TimelineTarget) -> None:
        """Bind to one session's target."""
        self._target = target
        self._session: aiohttp.ClientSession | None = None
        self._session_loop: asyncio.AbstractEventLoop | None = None

    async def aclose(self) -> None:
        """Close the kept-alive connection; call when the conversation ends."""
        if self._session is not None and not self._session.closed:
            await self._session.close()
        self._session = None

    @property
    def url(self) -> str:
        """The internal ingest URL for this session."""
        base = self._target.api_url.rstrip("/")
        return f"{base}/api/v1/internal/interviews/{self._target.session_id}/events"

    @property
    def end_url(self) -> str:
        """The internal ending URL for this session."""
        base = self._target.api_url.rstrip("/")
        return f"{base}/api/v1/internal/interviews/{self._target.session_id}/end"

    async def post(
        self, events: list[dict[str, object]], *, return_context: bool = False
    ) -> dict[str, object]:
        """Land one batch and answer the acknowledgment.

        With return_context the acknowledgment carries the controller context
        as it stands after this batch folds (ICT-17), which saves the read the
        conversation would otherwise make right after a turn boundary. Raises
        TimelineRefusedError on any non-200 answer.
        """
        body: dict[str, object] = {"candidate_id": self._target.candidate_id, "events": events}
        if return_context:
            body["return_context"] = True
        return await self._send(self.url, body)

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Submit one typed proposal and answer what Go decided.

        The only route from a model to a candidate's ears. Nothing here is
        spoken; the answer carries a directive when the proposal was
        admissible, and a reason code when it was not.

        A refusal is an answer rather than an error, because the two kinds
        need different moves: `refused_stale_recompute` means the world moved
        while the model was thinking and the agent recomputes, while
        `refused_terminal` means it will never be admissible and the agent
        falls back to an approved template.

        With claim_for_speech an accepted directive is also claimed in the
        same transaction (ICT-17), and the answer's `claimed` says whether this
        caller is the one to speak it.
        """
        base = self._target.api_url.rstrip("/")
        body: dict[str, object] = {"candidate_id": self._target.candidate_id, "proposal": proposal}
        if claim_for_speech:
            body["claim_for_speech"] = True
        return await self._send(
            f"{base}/api/v1/internal/interviews/{self._target.session_id}/proposals", body
        )

    async def context(self) -> dict[str, object]:
        """Re-read the controller's projection as it now stands.

        The same read the worker makes at room-join, offered on the timeline
        so the conversation can repeat it. It has to be repeatable: the
        cursor and digest a proposal echoes are only meaningful while they
        describe the session's current state, and every folded event leaves
        that state - including the interviewer's own accepted directive.

        An unreadable projection answers empty here, unlike at join, and the
        caller keeps the one it has. Returning empty here must never be read
        as "no controller"; that distinction is the caller's to protect and
        `Conversation._refresh_context` is where it is. At join there is no
        projection to keep, so the worker reads through fetch_context and a
        failure is a failure.
        """
        try:
            return await fetch_context(self._target)
        except ContextUnavailableError:
            return {}

    async def report_speech(
        self, directive_id: str, event: str, heard_text: str = ""
    ) -> dict[str, object]:
        """Report speech started, completed or interrupted.

        `started` claims the directive, and the answer says whether this
        caller got it. A worker that did not claim must not speak: that is
        what stops a redelivered directive reaching the candidate twice.
        """
        base = self._target.api_url.rstrip("/")
        body: dict[str, object] = {"candidate_id": self._target.candidate_id, "event": event}
        if heard_text:
            body["heard_text"] = heard_text
        return await self._send(
            f"{base}/api/v1/internal/interviews/"
            f"{self._target.session_id}/directives/{directive_id}/speech",
            body,
        )

    async def end(self, reason: str) -> None:
        """Ask the platform to seal (ICT-10).

        The interviewer deciding the plan is finished used to stop the loop
        and nothing else, so the interview sat in progress until a grace
        window or a timeout closed it. The transcript was then sealed by
        something that only knew the candidate had gone quiet, and the record
        said the wrong thing about how the interview ended.

        No cursor is sent, because the agent does not have one: the server
        seals at what is accepted now, which is what puts a final segment
        landing during the request under the seal rather than after it.
        """
        await self._send(
            self.end_url, {"candidate_id": self._target.candidate_id, "reason": reason}
        )

    def _client(self) -> aiohttp.ClientSession:
        """The kept-alive session for this conversation's event loop.

        Recreated if the loop changed, because an aiohttp session belongs to
        the loop it was made on; the agent runs one loop, and tests run one
        per call.
        """
        loop = asyncio.get_running_loop()
        if self._session is None or self._session.closed or self._session_loop is not loop:
            self._session = aiohttp.ClientSession(
                timeout=aiohttp.ClientTimeout(total=10),
                headers={"Authorization": f"Bearer {self._target.service_token}"},
            )
            self._session_loop = loop
        return self._session

    async def _send(self, url: str, body: dict[str, object]) -> dict[str, object]:
        """POST one document to the internal surface, raising on any refusal."""
        async with self._client().post(url, json=body) as response:
            raw = await response.read()
            if response.status >= 400:
                raise TimelineRefusedError(response.status, raw.decode(errors="replace"))
        if not raw:
            return {}
        try:
            answered = json.loads(raw)
        except ValueError:
            return {}
        return answered if isinstance(answered, dict) else {}


@dataclass(frozen=True)
class Brief:
    """What the interviewer needs to run one session."""

    minutes: int
    persona_name: str
    persona_style: str
    persona_description: str
    role_title: str
    competencies: tuple[str, ...]
    plan: dict[str, object]
    # A retake: the one question to ask, and nothing after the answer.
    redo_question: str = ""
    # The engine-comparison arm the server assigned (ICT-21, DEC-41). Every
    # session is "composed" unless the server put it in the study's native
    # arm; the agent cannot decide that, because it never knows the mode.
    engine: str = "composed"


def brief_from_document(document: dict[str, Any]) -> Brief:
    """Map the platform's InterviewBrief onto what the interviewer reads.

    The arm is read as written and validated at startup, so an arm this
    worker does not know is named there rather than read as the default.
    """
    return Brief(
        minutes=int(document["minutes"]),
        persona_name=str(document["persona"]["name"]),
        persona_style=str(document["persona"]["style"]),
        persona_description=str(document["persona"]["description"]),
        role_title=str(document["role"]["title"]),
        competencies=tuple(str(c) for c in document["role"]["competencies"]),
        plan=dict(document.get("plan") or {}),
        redo_question=str((document.get("redo_of") or {}).get("question") or ""),
        engine=str(document.get("engine") or "composed"),
    )


async def fetch_brief(target: TimelineTarget) -> Brief:
    """Read the session's brief from the internal surface."""
    return await asyncio.to_thread(_fetch_brief_blocking, target)


class ContextUnavailableError(Exception):
    """The controller's projection could not be read.

    Distinct from a session with no controller, which the platform answers
    with an empty projection on purpose. Treating a failed read as that would
    run a session the platform meant to control without the controller, and
    the candidate would hear words nothing had authorized.
    """


async def fetch_context(target: TimelineTarget) -> dict[str, object]:
    """Read the controller's projection: what the model reasons from (ICT-13).

    An empty dict when the platform runs this session without a controller,
    which it says with an empty projection. ContextUnavailableError when the read
    failed, after one retry: a failed read is not a session without a
    controller, and the caller decides what a failure means where it is.
    """
    return await asyncio.to_thread(_fetch_context_blocking, target)


def _fetch_context_blocking(target: TimelineTarget, attempts: int = 2) -> dict[str, object]:
    base = target.api_url.rstrip("/")
    url = (
        f"{base}/api/v1/internal/interviews/{target.session_id}/context"
        f"?candidate_id={target.candidate_id}"
    )
    request = urllib.request.Request(
        url, headers={"Authorization": f"Bearer {target.service_token}"}
    )
    failure: Exception | None = None
    for _ in range(max(attempts, 1)):
        try:
            with urllib.request.urlopen(request, timeout=10) as response:
                document = json.loads(response.read())
        except (urllib.error.HTTPError, OSError, ValueError) as error:
            failure = error
            continue
        return dict(document) if isinstance(document, dict) else {}
    raise ContextUnavailableError(str(failure))


def _fetch_brief_blocking(target: TimelineTarget) -> Brief:
    base = target.api_url.rstrip("/")
    url = (
        f"{base}/api/v1/internal/interviews/{target.session_id}/brief"
        f"?candidate_id={target.candidate_id}"
    )
    request = urllib.request.Request(
        url, headers={"Authorization": f"Bearer {target.service_token}"}
    )
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            document = json.loads(response.read())
    except urllib.error.HTTPError as error:
        try:
            detail = error.read().decode(errors="replace")
        except OSError:
            detail = ""
        raise TimelineRefusedError(error.code, detail) from error
    return brief_from_document(document)
