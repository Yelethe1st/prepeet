"""Every authorization and session control, driven against the local stack.

A script rather than a runbook, because a runbook nobody has executed is a
claim. Each check prints what it actually observed, so a failure says which
request answered what rather than that something is wrong.

What it covers, in the order it runs: a cross-origin write, rotation under two
simultaneous refreshes, step-up and its recovery, the role and assignment and
verification rules against a real workspace, the OAuth browser binding, and the
rate limiter's canonical subject.

Prerequisites:

    make local-up && make migrate && make publish-content
    # the API, with an OAuth provider configured so the sign-in start is
    # reachable. The authorize URL is never called by the server, and the token
    # URL points at a closed port so a callback fails locally.
    PREPEET_OAUTH_GOOGLE_CLIENT_ID=local-dev-client \
    PREPEET_OAUTH_GOOGLE_CLIENT_SECRET=local-dev-secret \
    PREPEET_OAUTH_GOOGLE_REDIRECT_URI=http://localhost:3000/auth/callback/google \
    PREPEET_OAUTH_GOOGLE_TOKEN_URL=http://127.0.0.1:9/token \
    PREPEET_OAUTH_GOOGLE_USERINFO_URL=http://127.0.0.1:9/userinfo \
      go run ./cmd/api
    # the worker, so verification email is delivered to Mailpit
    go run ./cmd/worker

    python3 infrastructure/local/checks/authorization_and_session.py

Addresses are confirmed through the email the product sends rather than by
setting a column, because reaching around the application would test the column
and not the flow somebody meets.

Ports come from infrastructure/local/.env on a machine where the defaults are
taken; MAILPIT below is the moved one.
"""

import json
import re
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

BASE = "http://localhost:8080/api/v1"
ORIGIN = "http://localhost:3000"
PASSWORD = "correct horse battery staple"

results = []


def record(name, ok, detail=""):
    results.append((name, ok, detail))
    print(f"{'PASS' if ok else 'FAIL'}  {name}" + (f"\n        {detail}" if detail else ""))


def call(path, body=None, method=None, cookies=None, origin=ORIGIN, headers=None):
    """One request. Answers status, decoded body, and the Set-Cookie headers."""
    data = json.dumps(body).encode() if body is not None else None
    head = {"Content-Type": "application/json"}
    if origin:
        head["Origin"] = origin
    if cookies:
        head["Cookie"] = "; ".join(f"{k}={v}" for k, v in cookies.items())
    if headers:
        head.update(headers)
    request = urllib.request.Request(
        BASE + path, data=data, method=method or ("POST" if data is not None else "GET"),
        headers=head)
    try:
        with urllib.request.urlopen(request) as response:
            raw = response.read()
            return response.status, (json.loads(raw) if raw else {}), response.headers.get_all("Set-Cookie") or []
    except urllib.error.HTTPError as error:
        raw = error.read()
        try:
            decoded = json.loads(raw) if raw else {}
        except ValueError:
            decoded = {"raw": raw.decode(errors="replace")}
        return error.code, decoded, error.headers.get_all("Set-Cookie") or []


def cookies_from(headers):
    jar = {}
    for header in headers:
        name, _, rest = header.partition("=")
        jar[name.strip()] = rest.split(";")[0]
    return jar


MAILPIT = "http://localhost:58025/api/v1"


def mail_for(recipient):
    """The most recent message sent to one address, by way of Mailpit."""
    with urllib.request.urlopen(f"{MAILPIT}/messages?limit=200") as response:
        listing = json.load(response)
    for message in listing.get("messages", []):
        if any(to.get("Address", "").lower() == recipient.lower()
               for to in message.get("To", [])):
            with urllib.request.urlopen(f"{MAILPIT}/message/{message['ID']}") as response:
                return json.load(response)
    return None


def address(prefix):
    return f"{prefix}-{uuid.uuid4().hex[:12]}@example.test"


def sign_up(label, kind="candidate", name=None):
    email = address(label)
    body = {"email": email, "password": PASSWORD, "account_type": kind}
    if name:
        body["organisation_name"] = name
    status, payload, _ = call("/auth/register", body)
    if status != 202:
        raise SystemExit(f"register {kind} answered {status}: {payload}")
    return email


def sign_in(email):
    status, payload, headers = call("/auth/login", {"email": email, "password": PASSWORD})
    if status != 200:
        raise SystemExit(f"login answered {status}: {payload}")
    return cookies_from(headers), payload


def confirm(email):
    """Verify an address the way a person does: the email, then the link.

    Through the product rather than through the database, because reaching
    around the application to set a flag would test the flag and not the flow,
    and the flow is what somebody actually meets.
    """
    # Registration already sent one, and the resend cooldown is one per address
    # per minute, so asking again is refused rather than helpful.
    message = None
    for _ in range(60):
        message = mail_for(email)
        if message:
            break
        time.sleep(0.5)
    if message is None:
        status, payload, _ = call("/auth/email/request",
                                  {"kind": "verify_email", "email": email})
        if status != 202:
            return False, f"no email arrived and requesting one answered {status}"
        for _ in range(60):
            message = mail_for(email)
            if message:
                break
            time.sleep(0.5)
    if message is None:
        return False, "no verification email arrived in Mailpit"
    body = (message.get("Text") or "") + (message.get("HTML") or "")
    found = re.search(r"token=([A-Za-z0-9_\-]+)", body)
    if not found:
        return False, f"no token in the email: {body[:160]}"
    status, payload, _ = call("/auth/email/verify", {"token": found.group(1)})
    if status not in (200, 204):
        return False, f"verifying answered {status}: {payload}"
    return True, found.group(1)[:12]


print("=" * 72)
print("Finding 6 — an unsafe request from another origin")
print("=" * 72)
status, payload, _ = call("/auth/login", {"email": "a@b.test", "password": "x"},
                          origin="https://evil.example")
code = payload.get("error", {}).get("code")
record("another origin is refused with its own code",
       status == 403 and code == "CROSS_ORIGIN_REFUSED", f"{status} {code}")
record("the refusal carries a request id somebody can quote",
       bool(payload.get("error", {}).get("request_id")),
       payload.get("error", {}).get("request_id", "(none)"))
status, _, _ = call("/catalog/disciplines", origin="https://evil.example")
record("a read from another origin is untouched", status in (200, 401), str(status))

print()
print()
print("=" * 72)
print("Finding 4 — rotation is atomic, and the tenant survives it")
print("=" * 72)
rotator = sign_up("rotate")
jar, _ = sign_in(rotator)
refresh_cookie = {"prepeet_refresh": jar["prepeet_refresh"]}

outcomes = []
lock = threading.Lock()


def rotate():
    status, payload, headers = call("/auth/refresh", {}, cookies=refresh_cookie)
    with lock:
        outcomes.append((status, cookies_from(headers).get("prepeet_session")))


threads = [threading.Thread(target=rotate) for _ in range(2)]
for thread in threads:
    thread.start()
for thread in threads:
    thread.join()

issued = [o for o in outcomes if o[0] == 200]
record("two simultaneous refreshes issue exactly one successor",
       len(issued) == 1, f"outcomes {[o[0] for o in outcomes]}")

print()
print("=" * 72)
print("Finding 7 — step-up has a way out of it")
print("=" * 72)
stepper = sign_up("stepup")
jar, _ = sign_in(stepper)
session_cookie = {"prepeet_session": jar["prepeet_session"]}

status, payload, headers = call("/auth/reauthenticate", {"password": "not-the-password"},
                                cookies=session_cookie)
record("a wrong password does not prove anything", status == 401, str(status))
status, _, _ = call("/me", cookies=session_cookie)
record("and the session it was holding still works", status == 200, str(status))

status, payload, headers = call("/auth/reauthenticate", {"password": PASSWORD},
                                cookies=session_cookie)
stepped = cookies_from(headers)
record("the right password answers a fresh session",
       status == 200 and stepped.get("prepeet_session", "") not in ("", jar["prepeet_session"]),
       str(status))
status, _, _ = call("/me", cookies=session_cookie)
record("and the session it replaced is gone", status == 401, str(status))

print()
print("=" * 72)
print("Findings 1, 2 and 8 — roles, assignments and a confirmed address")
print("=" * 72)
owner_email = sign_up("owner", kind="organisation", name="Acme Testing")
ok, detail = confirm(owner_email)
record("an address is confirmed through the email it was sent", ok, detail)
owner_jar, _ = sign_in(owner_email)
owner = {"prepeet_session": owner_jar["prepeet_session"]}

status, me, _ = call("/me", cookies=owner)
tenants = me.get("memberships", [])
if not tenants:
    record("an organisation registration created a workspace", False, json.dumps(me)[:200])
    raise SystemExit(1)
tenant_id = tenants[0]["tenant_id"]
record("an organisation registration created a workspace", True, tenant_id)

status, _, _ = call("/me/active-tenant", {"tenant_id": tenant_id}, method="PUT", cookies=owner)
record("the owner selected it", status in (200, 204), str(status))

create = {"name": "Backend hiring", "role_reference": "rl_swe", "jurisdiction": "GB"}
status, payload, _ = call("/campaigns", create, cookies=owner)
record("a confirmed owner may create a campaign", status in (200, 201),
       f"{status} {json.dumps(payload)[:160]}")
campaign_id = payload.get("id", "")

# An unconfirmed member of the same workspace.
member_email = sign_up("member")
member_jar, _ = sign_in(member_email)
member = {"prepeet_session": member_jar["prepeet_session"]}
status, payload, _ = call("/tenant/members",
                          {"email": member_email, "role": "recruiter"}, cookies=owner)
invited = status in (200, 201)
record("the owner invited a recruiter", invited, f"{status} {json.dumps(payload)[:140]}")
if invited:
    call("/me/active-tenant", {"tenant_id": tenant_id}, method="PUT", cookies=member)
    status, payload, _ = call("/campaigns", create, cookies=member)
    record("an unconfirmed recruiter may not create a campaign (DEC-25)",
           status == 403, f"{status} {payload.get('error', {}).get('code', '')}")
    confirm(member_email)
    status, payload, _ = call("/campaigns", create, cookies=member)
    record("confirming the address is the whole difference",
           status in (200, 201), str(status))
    if campaign_id:
        status, payload, _ = call(f"/campaigns/{campaign_id}/open", {}, cookies=member)
        record("a recruiter nobody assigned may not open somebody else's campaign",
               status in (403, 404), f"{status} {payload.get('error', {}).get('code', '')}")

# A viewer.
viewer_email = sign_up("viewer")
confirm(viewer_email)
viewer_jar, _ = sign_in(viewer_email)
viewer = {"prepeet_session": viewer_jar["prepeet_session"]}
status, payload, _ = call("/tenant/members",
                          {"email": viewer_email, "role": "viewer"}, cookies=owner)
if status in (200, 201):
    call("/me/active-tenant", {"tenant_id": tenant_id}, method="PUT", cookies=viewer)
    status, _, _ = call("/campaigns", cookies=viewer)
    record("a viewer may still read campaigns", status == 200, str(status))
    status, payload, _ = call("/campaigns", create, cookies=viewer)
    record("a viewer may not create one (finding 1)",
           status == 403, f"{status} {payload.get('error', {}).get('code', '')}")
    if campaign_id:
        for name, path, body, method in [
            ("open it", f"/campaigns/{campaign_id}/open", {}, "POST"),
            ("issue an invitation", f"/campaigns/{campaign_id}/invitations",
             {"email": address("candidate")}, "POST"),
            ("submit the job context", f"/campaigns/{campaign_id}/job-context",
             {"description": "a role"}, "PUT"),
        ]:
            status, payload, _ = call(path, body, method=method, cookies=viewer)
            record(f"a viewer may not {name}", status == 403,
                   f"{status} {payload.get('error', {}).get('code', '')}")
else:
    record("the owner invited a viewer", False, f"{status} {json.dumps(payload)[:140]}")

print()
print("=" * 72)
print("Finding 3 — the OAuth browser binding")
print("=" * 72)
status, payload, _ = call("/auth/oauth/providers")
providers = payload.get("providers", []) if status == 200 else []
if not providers:
    record("cannot be reached locally: no OAuth provider is configured", False,
           "set PREPEET_OAUTH_GOOGLE_CLIENT_ID, _CLIENT_SECRET and _REDIRECT_URI")
else:
    status, payload, headers = call("/auth/oauth/google/start", {})
    jar = cookies_from(headers)
    raw = "; ".join(headers)
    state = payload.get("state", "")
    record("starting a sign-in sets a binding cookie",
           status == 200 and "prepeet_oauth" in jar, f"{status} {', '.join(jar) or '(none)'}")
    record("the binding is HttpOnly, so no script can copy it to another browser",
           "HttpOnly" in raw, raw[:120])
    record("and it is scoped to the callback path",
           "/api/v1/auth/oauth" in raw, raw[:160])
    record("the binding is not also in the body",
           state != "" and jar.get("prepeet_oauth", "?") not in json.dumps(payload),
           "state is returned, the binding is not")

    # The same state, completed from a browser holding nothing.
    status, payload, _ = call("/auth/oauth/google/callback",
                              {"state": state, "code": "a-code"})
    without = payload.get("error", {}).get("code")
    record("a callback with no binding is refused before the provider is called",
           status == 409 and without == "OAUTH_STATE_INVALID", f"{status} {without}")

    # And with the binding, the refusal is the provider rather than the state,
    # which is what shows the binding was the thing being checked.
    status, payload, headers = call("/auth/oauth/google/start", {})
    jar = cookies_from(headers)
    state = payload.get("state", "")
    status, payload, _ = call("/auth/oauth/google/callback",
                              {"state": state, "code": "a-code"},
                              cookies={"prepeet_oauth": jar["prepeet_oauth"]})
    with_binding = payload.get("error", {}).get("code")
    record("with the binding it gets past the check and reaches the provider",
           with_binding != "OAUTH_STATE_INVALID", f"{status} {with_binding} "
           "(the provider is a closed port here, so this failure is the "
           "exchange rather than the binding)")

print("=" * 72)
print("Finding 5 — one address is one limiter subject")
print("=" * 72)
print("  Last, because it deliberately exhausts an allowance. A rerun inside")
print("  the 15 minute window needs the window to pass, or a bigger local")
print("  PREPEET_AUTH_ATTEMPTS_PER_ADDRESS.")
victim = sign_up("limiter")
refusals = 0
for typed in [victim, victim.upper(), f"  {victim}  ", victim.capitalize()] * 20:
    status, payload, _ = call("/auth/login", {"email": typed, "password": "wrong-one"})
    if status == 429:
        refusals += 1
        break
record("attempts across casings share one allowance", refusals > 0,
       "a 429 arrived, so the variants were counted together"
       if refusals else "no variant ever met the limit")

print()
print("=" * 72)
summary = [(n, ok) for n, ok, _ in results]
failed = [n for n, ok in summary if not ok]
print(f"{len(summary) - len(failed)} of {len(summary)} checks passed")
for name in failed:
    print(f"  FAILED: {name}")
