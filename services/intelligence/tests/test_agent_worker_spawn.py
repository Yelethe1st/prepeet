"""The worker's entrypoint has to survive being sent to a job subprocess.

LiveKit runs each job in its own process and hands the child its entrypoint
by pickling it. Python's spawn start method, the default on macOS, pickles a
function by qualified name, so only a function the child can import again
survives. An entrypoint defined inside another function cannot be named that
way: every dispatched job then dies in the parent with a PicklingError before
it ever joins the room, and the candidate sits in a room that stays empty
while the worker looks registered and healthy.

The rest of worker.py is SDK glue excluded from unit coverage. This is not
glue: it is the property that decides whether any interview happens at all.
"""

from __future__ import annotations

import pickle

from prepeet_ai.agent import worker


def test_the_entrypoint_survives_being_sent_to_a_job_process() -> None:
    restored = pickle.loads(pickle.dumps(worker.entrypoint))
    assert restored is worker.entrypoint


def test_the_entrypoint_is_reachable_by_the_name_it_pickles_under() -> None:
    # Pickle stores the qualified name and the child re-imports it, so a name
    # that does not resolve at module level fails in the child rather than
    # here. Asserting both ends keeps a later refactor from reintroducing a
    # nested definition that happens to pickle in this process.
    assert worker.entrypoint.__qualname__ == "entrypoint"
    assert getattr(worker, worker.entrypoint.__name__) is worker.entrypoint
