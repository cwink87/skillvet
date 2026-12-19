#!/usr/bin/env python3
"""Prune always-pass assertions from a skillvet eval manifest.

Usage:
    prune_always_pass_assertions.py [--apply] <eval-report.json> <evals-manifest.json>

The eval report must come from a paired or multi-run skillvet eval:

    skillvet eval --runs 3 --pass-threshold 1.0 --paired --json <skill-dir>

By default this script is a dry run: it prints what would be removed and
requires --apply to edit the manifest. It removes only assertions whose
assertion_hygiene status is always_pass; mixed assertions are kept, while
always_fail and unverifiable assertions are kept and reported for manual review.

Exit codes:
    0  success (including dry-run)
    2  usage, invalid input schema, or stale report/manifest mismatch
    3  file read/write error
"""

from __future__ import annotations

import argparse
import json
import os
import re
import sys
from pathlib import Path
from typing import Any


EXIT_USAGE = 2
EXIT_IO = 3


class ScriptError(Exception):
    def __init__(self, message: str, code: int = EXIT_USAGE) -> None:
        super().__init__(message)
        self.code = code


def load_json(path: Path, label: str) -> Any:
    try:
        raw = path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as exc:
        raise ScriptError(f"cannot read {label} {path}: {exc}", EXIT_IO) from exc
    try:
        return json.loads(raw)
    except json.JSONDecodeError as exc:
        raise ScriptError(f"invalid {label} JSON {path}: {exc}", EXIT_USAGE) from exc


def validate_hygiene(report: Any) -> list[dict[str, Any]]:
    if not isinstance(report, dict) or "assertion_hygiene" not in report:
        raise ScriptError(
            "eval report must include assertion_hygiene; run skillvet eval with --runs > 1 or --paired"
        )
    entries = report["assertion_hygiene"]
    if not isinstance(entries, list):
        raise ScriptError("eval report assertion_hygiene must be an array")
    validated: list[dict[str, Any]] = []
    for i, entry in enumerate(entries):
        if not isinstance(entry, dict):
            raise ScriptError(f"assertion_hygiene[{i}] must be an object")
        case_id = entry.get("case_id")
        index = entry.get("index")
        assertion_type = entry.get("type")
        value = entry.get("value")
        status = entry.get("status")
        if not isinstance(case_id, str) or not case_id:
            raise ScriptError(f"assertion_hygiene[{i}].case_id must be a non-empty string")
        if not isinstance(index, int) or isinstance(index, bool) or index < 0:
            raise ScriptError(f"assertion_hygiene[{i}].index must be a non-negative integer")
        if not isinstance(assertion_type, str) or not assertion_type:
            raise ScriptError(f"assertion_hygiene[{i}].type must be a non-empty string")
        if not isinstance(value, str):
            raise ScriptError(f"assertion_hygiene[{i}].value must be a string")
        if not isinstance(status, str) or not status:
            raise ScriptError(f"assertion_hygiene[{i}].status must be a non-empty string")
        validated.append(
            {
                "case_id": case_id,
                "index": index,
                "type": assertion_type,
                "value": value,
                "status": status,
            }
        )
    return validated


def validate_manifest(manifest: Any) -> dict[str, Any]:
    if not isinstance(manifest, dict):
        raise ScriptError("eval manifest must be a JSON object")
    cases = manifest.get("cases")
    if not isinstance(cases, list):
        raise ScriptError("eval manifest must contain a cases array")
    seen_ids: set[str] = set()
    for i, case in enumerate(cases):
        if not isinstance(case, dict):
            raise ScriptError(f"manifest cases[{i}] must be an object")
        case_id = case.get("id")
        if not isinstance(case_id, str) or not case_id:
            raise ScriptError(f"manifest cases[{i}].id must be a non-empty string")
        if case_id in seen_ids:
            raise ScriptError(f"manifest has duplicate case id {case_id!r}")
        seen_ids.add(case_id)
        if "assertions" in case:
            assertions = case["assertions"]
            if not isinstance(assertions, list):
                raise ScriptError(f"manifest case {case_id!r} assertions must be an array")
            for j, assertion in enumerate(assertions):
                if not isinstance(assertion, dict):
                    raise ScriptError(f"manifest case {case_id!r} assertions[{j}] must be an object")
                if not isinstance(assertion.get("type"), str) or not isinstance(assertion.get("value"), str):
                    raise ScriptError(
                        f"manifest case {case_id!r} assertions[{j}] must have string type and value"
                    )
    return manifest


def index_hygiene(entries: list[dict[str, Any]]) -> dict[str, dict[int, dict[str, Any]]]:
    by_case: dict[str, dict[int, dict[str, Any]]] = {}
    for entry in entries:
        case_entries = by_case.setdefault(entry["case_id"], {})
        idx = entry["index"]
        if idx in case_entries:
            raise ScriptError(
                f"duplicate assertion_hygiene entry for case {entry['case_id']!r} index {idx}"
            )
        case_entries[idx] = entry
    return by_case


def prune_manifest(
    manifest: dict[str, Any], entries: list[dict[str, Any]]
) -> tuple[dict[str, Any], list[dict[str, Any]], list[dict[str, Any]]]:
    by_case = index_hygiene(entries)
    always_pass_matched: set[tuple[str, int]] = set()
    removed: list[dict[str, Any]] = []
    kept_notes: list[dict[str, Any]] = []

    for case in manifest["cases"]:
        case_id = case["id"]
        case_entries = by_case.get(case_id, {})
        assertions = case.get("assertions")
        if not isinstance(assertions, list):
            continue
        new_assertions: list[dict[str, Any]] = []
        for idx, assertion in enumerate(assertions):
            entry = case_entries.get(idx)
            if entry is None:
                new_assertions.append(assertion)
                continue
            if entry["type"] != assertion["type"] or entry["value"] != assertion["value"]:
                raise ScriptError(
                    f"eval report and manifest are out of sync at case {case_id!r} assertion {idx}; "
                    "rerun skillvet eval before pruning"
                )
            if entry["status"] == "always_pass":
                always_pass_matched.add((case_id, idx))
                removed.append(entry)
            else:
                new_assertions.append(assertion)
                if entry["status"] in {"always_fail", "unverifiable"}:
                    kept_notes.append(entry)
        if new_assertions:
            case["assertions"] = new_assertions
        else:
            case.pop("assertions", None)
            if not case.get("expected_output"):
                raise ScriptError(
                    f"case {case_id!r} would have no assertions and no expected_output; "
                    "add expected_output before pruning"
                )

    expected_always_pass = {
        (entry["case_id"], entry["index"])
        for entry in entries
        if entry["status"] == "always_pass"
    }
    missing = expected_always_pass - always_pass_matched
    if missing:
        missing_labels = ", ".join(f"{case}[{idx}]" for case, idx in sorted(missing))
        raise ScriptError(
            f"eval report and manifest are out of sync for always_pass entries: {missing_labels}; "
            "rerun skillvet eval before pruning"
        )
    return manifest, removed, kept_notes


def serialize_manifest(manifest: dict[str, Any]) -> str:
    text = json.dumps(manifest, indent=2, ensure_ascii=False) + "\n"
    return re.sub(
        r'        \{\n          "type": ("(?:[^"\\]|\\.)*"),\n          "value": ("(?:[^"\\]|\\.)*")\n        \}',
        r'        {"type": \1, "value": \2}',
        text,
    )


def write_manifest(path: Path, manifest: dict[str, Any]) -> None:
    serialized = serialize_manifest(manifest)
    temp_path = path.with_name(f".{path.name}.tmp.{os.getpid()}")
    try:
        temp_path.write_text(serialized, encoding="utf-8")
        os.replace(temp_path, path)
    except OSError as exc:
        try:
            temp_path.unlink(missing_ok=True)
        except OSError:
            pass
        raise ScriptError(f"cannot write manifest {path}: {exc}", EXIT_IO) from exc


def format_entry(entry: dict[str, Any]) -> str:
    return (
        f"{entry['case_id']}[{entry['index']}] {entry['type']} "
        f"{entry['value']!r} ({entry['status']})"
    )


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        prog="prune_always_pass_assertions.py",
        description=(
            "Remove always-pass assertions from a skillvet eval manifest using a paired/match "
            "run's assertion_hygiene report. Dry-run by default; pass --apply to edit."
        ),
        epilog="Example: prune_always_pass_assertions.py --apply eval.json evals/evals.json",
    )
    parser.add_argument("report", type=Path, help="skillvet eval --json report file")
    parser.add_argument("manifest", type=Path, help="evals/evals.json manifest to update")
    parser.add_argument(
        "--apply",
        action="store_true",
        help="write the updated manifest (default is dry-run)",
    )
    args = parser.parse_args(argv)

    try:
        report = load_json(args.report, "eval report")
        manifest = load_json(args.manifest, "eval manifest")
        entries = validate_hygiene(report)
        manifest = validate_manifest(manifest)
        updated, removed, kept_notes = prune_manifest(manifest, entries)
        if args.apply:
            write_manifest(args.manifest, updated)
        status_counts: dict[str, int] = {}
        for entry in entries:
            status_counts[entry["status"]] = status_counts.get(entry["status"], 0) + 1
        for entry in removed:
            print(f"remove: {format_entry(entry)}")
        for entry in kept_notes:
            print(f"review: {format_entry(entry)}")
        if args.apply:
            print(f"updated {args.manifest}: removed {len(removed)} always-pass assertion(s)")
        else:
            print(f"dry-run {args.manifest}: would remove {len(removed)} always-pass assertion(s)")
            if removed:
                print("rerun with --apply to update the manifest")
        summary = ", ".join(f"{key}={status_counts[key]}" for key in sorted(status_counts))
        print(f"hygiene: {summary or 'no assertions'}")
        return 0
    except ScriptError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return exc.code


if __name__ == "__main__":
    raise SystemExit(main())
