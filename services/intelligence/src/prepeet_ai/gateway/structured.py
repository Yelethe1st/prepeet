"""Structured output: reading a model's reply as the object that was asked for.

Provider-side schema enforcement is not a trust boundary, and a local
server may offer none at all. So every reply is read strictly here and
validated against the stage's own schema, whatever the provider claimed
to enforce. The validator implements the subset of JSON Schema the
stages actually write, because a dependency that parses the whole
standard buys nothing a stage uses and adds a runtime the container has
to carry.
"""

from __future__ import annotations

import json
from typing import Any

__all__ = ["parse_object", "provider_schema", "schema_problems"]


def parse_object(text: str) -> dict[str, Any] | None:
    """Read the reply as one JSON object, or answer None.

    Strict on purpose. The one accommodation is a fenced code block,
    because every provider wraps JSON in one sometimes and refusing that
    would be refusing a correct answer for its packaging. Everything else
    that does not parse is a model that did not do what it was told.
    """
    body = text.strip()
    if body.startswith("```"):
        body = body.split("\n", 1)[-1]
        if body.rstrip().endswith("```"):
            body = body.rstrip()[: -len("```")]
    try:
        parsed = json.loads(body)
    except ValueError:
        return None
    if not isinstance(parsed, dict):
        return None
    return parsed


_TYPES: dict[str, type | tuple[type, ...]] = {
    "object": dict,
    "array": list,
    "string": str,
    "integer": int,
    "number": (int, float),
    "boolean": bool,
    "null": type(None),
}


def schema_problems(schema: dict[str, Any], value: Any, path: str = "$") -> list[str]:
    """Every way the value fails the schema, as paths an operator can read.

    A list rather than the first problem, because a repair attempt is
    handed the whole list and a model told one problem at a time is asked
    to guess the rest.
    """
    problems: list[str] = []
    expected = schema.get("type")
    if expected is not None:
        allowed = expected if isinstance(expected, list) else [expected]
        matched = False
        for name in allowed:
            kind = _TYPES.get(str(name))
            if kind is None:
                continue
            if isinstance(value, kind) and not (
                name in ("integer", "number") and isinstance(value, bool)
            ):
                matched = True
                break
        if not matched:
            problems.append(f"{path}: expected {expected}, got {type(value).__name__}")
            return problems

    if "enum" in schema and value not in schema["enum"]:
        problems.append(f"{path}: {value!r} is not one of {schema['enum']}")

    if isinstance(value, str):
        if "minLength" in schema and len(value) < schema["minLength"]:
            problems.append(f"{path}: shorter than {schema['minLength']}")
        if "maxLength" in schema and len(value) > schema["maxLength"]:
            problems.append(f"{path}: longer than {schema['maxLength']}")

    if isinstance(value, int | float) and not isinstance(value, bool):
        if "minimum" in schema and value < schema["minimum"]:
            problems.append(f"{path}: below {schema['minimum']}")
        if "maximum" in schema and value > schema["maximum"]:
            problems.append(f"{path}: above {schema['maximum']}")

    if isinstance(value, dict):
        for name in schema.get("required", []):
            if name not in value:
                problems.append(f"{path}.{name}: required")
        properties = schema.get("properties", {})
        for name, child in value.items():
            if name in properties:
                problems.extend(schema_problems(properties[name], child, f"{path}.{name}"))
            elif schema.get("additionalProperties") is False:
                problems.append(f"{path}.{name}: not in the schema")

    if isinstance(value, list):
        if "minItems" in schema and len(value) < schema["minItems"]:
            problems.append(f"{path}: fewer than {schema['minItems']} items")
        if "maxItems" in schema and len(value) > schema["maxItems"]:
            problems.append(f"{path}: more than {schema['maxItems']} items")
        items = schema.get("items")
        if isinstance(items, dict):
            for index, child in enumerate(value):
                problems.extend(schema_problems(items, child, f"{path}[{index}]"))
    return problems


# Constraints the stages write that the providers' constrained decoders do not
# accept (Anthropic rejects numeric, string-length and array-count bounds;
# OpenAI's strict mode varies by model). Removed from what the provider is
# sent and nothing else: schema_problems still reads them from the stage's own
# schema on every reply, so the bound is enforced here rather than there.
_LOCALLY_ENFORCED = frozenset(
    {
        "minimum",
        "maximum",
        "exclusiveMinimum",
        "exclusiveMaximum",
        "multipleOf",
        "minLength",
        "maxLength",
        "pattern",
        "minItems",
        "maxItems",
    }
)

# Outside prepeet-structured-1: the local validator does not read them, so a
# schema using them would be enforced by the provider alone.
_OUTSIDE_THE_SUBSET = ("$ref", "$defs", "definitions")


def provider_schema(schema: dict[str, Any], provider: str) -> tuple[dict[str, Any], list[str]]:
    """The schema a provider is sent for native enforcement, and why it cannot be.

    ADR-0029. Answers a translated copy and the problems that stop the
    provider enforcing it, empty when it can. The stage's schema is not
    changed. Problems are what translation cannot fix: an object left open,
    a keyword the subset does not have, and for OpenAI's strict mode an
    optional property, which strict mode cannot express.
    """
    problems: list[str] = []
    translated = _translate(schema, provider, "$", problems)
    return translated, problems


def _translate(node: Any, provider: str, path: str, problems: list[str]) -> Any:
    if not isinstance(node, dict):
        return node
    for keyword in _OUTSIDE_THE_SUBSET:
        if keyword in node:
            problems.append(f"{path}: {keyword} is outside prepeet-structured-1")
    out: dict[str, Any] = {}
    for key, value in node.items():
        if key in _LOCALLY_ENFORCED:
            continue
        if key == "properties" and isinstance(value, dict):
            out[key] = {
                name: _translate(child, provider, f"{path}.{name}", problems)
                for name, child in value.items()
            }
        elif key == "items":
            out[key] = _translate(value, provider, f"{path}[]", problems)
        else:
            out[key] = value
    if node.get("type") == "object":
        _check_object(node, provider, path, problems)
    return out


def _check_object(node: dict[str, Any], provider: str, path: str, problems: list[str]) -> None:
    """The rules both providers hold an object to, and OpenAI's extra one."""
    if node.get("additionalProperties") is not False:
        problems.append(f"{path}: an object must set additionalProperties to false")
    if provider != "anthropic":
        required = set(node.get("required", []))
        for name in node.get("properties", {}):
            if name not in required:
                problems.append(f"{path}.{name}: openai strict mode requires every property")
