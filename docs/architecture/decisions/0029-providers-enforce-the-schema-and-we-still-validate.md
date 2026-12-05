# ADR-0029: Providers that can enforce a stage's schema are asked to, and the gateway still validates

**Status:** Proposed  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-05  
**Review date:** 2027-06-05  
**Supersedes:** None  
**Superseded by:** None

Refines [ADR-0019](0019-model-providers-routing-and-budgets.md)'s gateway.

## Context

Every structured stage (extraction, evidence, evaluation, coaching) sends the gateway a
`ModelRequest` with a `response_schema`. The gateway then reads the reply with `parse_object` and
`schema_problems` in `gateway/structured.py`, and a reply that fails is repaired or refused.

Neither adapter passes the schema to the provider. `AnthropicAdapter.generate` calls `messages.create`
with only the system prompt and messages, and `gateway/routes.py` marks Anthropic routes
`structured_output="prompted"`. OpenAI routes are marked `"native"`, but the OpenAI-compatible adapter
sends no `response_format` either, so the capability claims something the code does not do.

The Anthropic Messages API now supports schema-constrained output through
`output_config: {format: {type: "json_schema", schema: ...}}`, and OpenAI's chat API supports a strict
JSON schema response format. Asking for the schema up front removes most parse failures and the repair
round trips they cost, in evaluation where latency is less visible and in cost everywhere.

`structured.py`'s own documentation is right that provider-side enforcement is not a trust boundary.
That stays true.

## Decision

1. **Each route's `structured_output` capability means what it says.** `native` routes send the stage's
   schema to the provider: Anthropic through `output_config.format` with `type: "json_schema"`, OpenAI
   and compatible servers that support it through a strict JSON-schema response format. `prompted`
   routes keep today's behaviour.
2. **Anthropic routes default to `native`**, and OpenAI routes become truly `native`.
3. **The gateway's validation is unchanged and still runs on every reply**, whatever the provider
   enforced. Provider enforcement reduces failures; it is not trusted to prevent them.
4. **Schemas are checked against each provider's accepted subset at startup.** `prepeet-structured-1`
   is the subset stages write; startup validation refuses a `native` route whose provider cannot accept
   a stage schema routed to it, rather than failing on the first live request.
5. **The record shows which mode ran.** The model-call record already carries the route version; it
   also carries `structured_mode: native | prompted`, so evaluation regressions can be split by it.

## Alternatives considered

**Keep prompting only.** Rejected: it pays for parse failures and repairs that the providers now
prevent at no extra cost.

**Trust provider enforcement and drop local validation.** Rejected: local and open-weight servers may
enforce nothing, providers' schema subsets differ, and the validation is the trust boundary.

**Use forced tool calls to get JSON.** Rejected: current Anthropic models reject forced `tool_choice`,
and structured output is the intended mechanism for returning JSON.

## Consequences

- Positive: fewer repair round trips and retries in evaluation, and capability flags that match code.
- Negative: each provider's schema subset must be tracked; the startup check makes a mismatch loud.

## Risks and mitigations

| Risk | Mitigation |
|---|---|
| A stage schema uses a keyword a provider rejects | Startup validation against the provider's subset; the route falls back to `prompted` only by explicit configuration, never silently |
| Constrained decoding changes answer quality | The QUA evaluation suite runs on `native` and `prompted` for each structured stage before the default changes |

## Reversibility and migration

A configuration change per route. No data migration.

## Validation

- The adapter tests assert the schema reaches the provider request for `native` routes and is absent
  for `prompted` ones.
- Parse-failure and repair rates per stage, from the model-call records, drop after the switch.
- The QUA suite shows no regression in evidence, rubric or coaching quality.
