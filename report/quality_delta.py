import argparse
from collections import Counter
import json
import os
from pathlib import Path, PurePosixPath
import re
import sys


SCHEMA_VERSION = 1
METADATA_FIELDS = ("source", "config", "scope", "checks")
POSITION = re.compile(r"(.+):([0-9]+):([0-9]+)\Z")
LINE_POSITION = re.compile(r"(.+):([0-9]+)\Z")
WINDOWS_DRIVE = re.compile(r"^[A-Za-z]:")


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON field")
        result[key] = value
    return result


def invalid_constant(_value):
    raise ValueError("invalid JSON constant")


def read_json(filename):
    options = {"object_pairs_hook": unique_object, "parse_constant": invalid_constant}
    if filename == "-":
        return json.load(sys.stdin, **options)
    with open(filename, encoding="utf-8") as stream:
        return json.load(stream, **options)


def nonempty_string(value):
    return isinstance(value, str) and bool(value.strip())


def string_list(value):
    return isinstance(value, list) and all(isinstance(item, str) for item in value)


def valid_scope(value):
    return nonempty_string(value) or (
        string_list(value)
        and bool(value)
        and all(nonempty_string(item) for item in value)
        and value == sorted(value)
    )


def safe_path(value):
    if not nonempty_string(value) or "\\" in value or WINDOWS_DRIVE.match(value):
        return None
    if any(ord(character) < 32 or ord(character) == 127 for character in value):
        return None
    path = PurePosixPath(value)
    if path.is_absolute() or ".." in path.parts or path == PurePosixPath("."):
        return None
    return path.as_posix()


def project_path(value, root):
    if not nonempty_string(value):
        return None
    path = Path(value)
    if path.is_absolute():
        try:
            return safe_path(path.relative_to(root).as_posix())
        except ValueError:
            return None
    return safe_path(value)


def valid_line(value):
    return type(value) is int and value > 0


def validate_metadata(envelope):
    reasons = []
    if type(envelope.get("schema_version")) is not int or envelope["schema_version"] != SCHEMA_VERSION:
        reasons.append("unsupported or missing schema_version")
    for field in ("source", "revision", "config"):
        if not nonempty_string(envelope.get(field)):
            reasons.append(f"invalid or missing {field}")
    if not valid_scope(envelope.get("scope")):
        reasons.append("invalid or missing scope")
    checks = envelope.get("checks")
    if not string_list(checks) or not checks or not all(nonempty_string(check) for check in checks):
        reasons.append("invalid or missing checks")
    return reasons


def validate_snapshot(envelope):
    if not isinstance(envelope, dict):
        return ["snapshot must be a JSON object"], Counter()
    reasons = validate_metadata(envelope)
    if envelope.get("complete") is not True:
        reasons.append("snapshot not explicitly complete")
    if "errors" in envelope:
        if not string_list(envelope["errors"]):
            reasons.append("invalid errors field")
        elif envelope["errors"]:
            reasons.append("snapshot reports capture errors")
    diagnostics = envelope.get("diagnostics")
    if not isinstance(diagnostics, list):
        return reasons + ["invalid or missing diagnostics"], Counter()
    checks = set(envelope["checks"]) if string_list(envelope.get("checks")) else set()
    counts = Counter()
    for diagnostic in diagnostics:
        if not isinstance(diagnostic, dict):
            reasons.append("malformed diagnostic")
            continue
        check = diagnostic.get("check")
        message = diagnostic.get("message")
        path = safe_path(diagnostic.get("path"))
        if (
            not nonempty_string(check)
            or not isinstance(message, str)
            or path is None
            or ("line" in diagnostic and not valid_line(diagnostic["line"]))
        ):
            reasons.append("malformed diagnostic")
            continue
        if check not in checks:
            reasons.append("diagnostic refers to undeclared check")
            continue
        counts[(check, path, message)] += 1
    return list(dict.fromkeys(reasons)), counts


def records(counts):
    return [
        {"check": check, "path": path, "message": message, "count": count}
        for (check, path, message), count in sorted(counts.items())
    ]


def delta(base_filename, current_filename):
    report = {"status": "incomparable", "reasons": [], "added": [], "removed": [], "unchanged": []}
    snapshots = []
    for label, filename in (("base", base_filename), ("current", current_filename)):
        try:
            snapshot = read_json(filename)
        except (OSError, UnicodeError, ValueError, RecursionError):
            report["reasons"].append(f"{label}: unreadable or malformed JSON")
            continue
        reasons, counts = validate_snapshot(snapshot)
        report["reasons"].extend(f"{label}: {reason}" for reason in reasons)
        snapshots.append((snapshot, counts))
    if report["reasons"]:
        return report
    (base, base_counts), (current, current_counts) = snapshots
    for field in METADATA_FIELDS:
        before, after = base[field], current[field]
        if field == "checks":
            before, after = set(before), set(after)
        if before != after:
            report["reasons"].append(f"different {field}")
    if report["reasons"]:
        return report
    report.update(
        status="comparable",
        added=records(current_counts - base_counts),
        removed=records(base_counts - current_counts),
        unchanged=records(base_counts & current_counts),
    )
    return report


def tool_diagnostic(errors, checks, root, check, filename, message, line):
    if not nonempty_string(check) or not isinstance(message, str) or not valid_line(line):
        errors.append("malformed tool diagnostic")
        return
    if check not in checks:
        errors.append("tool diagnostic refers to undeclared check")
        return
    path = project_path(filename, root)
    if path is None:
        errors.append("tool diagnostic has no safe project-relative path")
        return
    return {"check": check, "path": path, "message": message, "line": line}


def go_analysis(data, checks, root, diagnostics, errors):
    if not isinstance(data, dict):
        errors.append("expected go-analysis package map")
        return
    counts = Counter()
    for package, analyzers in data.items():
        if not nonempty_string(package) or not isinstance(analyzers, dict):
            errors.append("malformed go-analysis package or package error")
            continue
        package_counts = Counter()
        for check, findings in analyzers.items():
            if not isinstance(findings, list):
                errors.append("go-analysis analyzer or package error")
                continue
            if check not in checks:
                errors.append("go-analysis reported undeclared analyzer")
                continue
            for finding in findings:
                if not isinstance(finding, dict) or not isinstance(finding.get("posn"), str):
                    errors.append("malformed go-analysis diagnostic")
                    continue
                position = POSITION.fullmatch(finding["posn"]) or LINE_POSITION.fullmatch(finding["posn"])
                if position is None:
                    errors.append("malformed go-analysis position")
                    continue
                try:
                    line = int(position[2])
                    column = int(position[3]) if position.lastindex == 3 else None
                except ValueError:
                    errors.append("malformed go-analysis position")
                    continue
                diagnostic = tool_diagnostic(errors, checks, root, check, position[1], finding.get("message"), line)
                if diagnostic is not None:
                    package_counts[(check, diagnostic["path"], diagnostic["message"], line, column)] += 1
        for identity, count in package_counts.items():
            counts[identity] = max(counts[identity], count)
    for (check, path, message, line, _column), count in counts.items():
        diagnostics.extend({"check": check, "path": path, "message": message, "line": line} for _ in range(count))


def validate_lint_checks(report, checks, errors):
    if "Linters" not in report:
        return
    linters = report["Linters"]
    if not isinstance(linters, list):
        errors.append("malformed golangci-lint Linters metadata")
        return
    names = set()
    enabled = set()
    for linter in linters:
        if not isinstance(linter, dict):
            errors.append("malformed golangci-lint linter metadata")
            return
        name, active = linter.get("Name"), linter.get("Enabled", False)
        if not nonempty_string(name) or name in names or type(active) is not bool:
            errors.append("malformed golangci-lint linter metadata")
            return
        names.add(name)
        if active:
            enabled.add(name)
    if enabled != checks:
        errors.append("golangci-lint enabled linters differ from declared checks")


def golangci_lint(data, checks, root, diagnostics, errors):
    if not isinstance(data, dict) or "Issues" not in data or not isinstance(data.get("Report"), dict):
        errors.append("expected golangci-lint Issues and Report envelope")
        return
    report = data["Report"]
    if any(container.get(key) for container in (data, report) for key in ("Error", "Errors", "error", "errors")):
        errors.append("golangci-lint report contains capture errors")
    if any(container.get(key) for container in (data, report) for key in ("Warnings", "warnings")):
        errors.append("golangci-lint capture contains warnings; completeness is uncertain")
    if any(container.get(key, False) is not False for container in (data, report) for key in ("IsPartial", "Partial")):
        errors.append("golangci-lint capture is partial or has invalid partial metadata")
    validate_lint_checks(report, checks, errors)
    issues = data["Issues"]
    if issues is None:
        return
    if not isinstance(issues, list):
        errors.append("malformed golangci-lint Issues field")
        return
    for issue in issues:
        if not isinstance(issue, dict) or not isinstance(issue.get("Pos"), dict):
            errors.append("malformed golangci-lint diagnostic")
            continue
        check = issue.get("FromLinter")
        if check == "typecheck":
            errors.append("golangci-lint reports package/typecheck error")
            continue
        position = issue["Pos"]
        diagnostic = tool_diagnostic(errors, checks, root, check, position.get("Filename"), issue.get("Text"), position.get("Line"))
        if diagnostic is not None:
            diagnostics.append(diagnostic)


def normalize(args):
    envelope = {
        "schema_version": SCHEMA_VERSION,
        "source": args.source,
        "revision": args.revision,
        "scope": args.scope if args.scope is not None else sorted(args.package),
        "config": args.config,
        "checks": sorted(set(args.check)),
        "complete": False,
        "diagnostics": [],
    }
    errors = validate_metadata(envelope)
    if not args.complete:
        errors.append("capture not explicitly complete")
    if args.error:
        errors.append("caller reported capture errors")
    try:
        data = read_json(args.input)
    except (OSError, UnicodeError, ValueError, RecursionError):
        errors.append("unreadable or malformed tool JSON")
    else:
        adapter = {"go-analysis": go_analysis, "golangci-lint": golangci_lint}[args.source]
        root = Path(os.path.abspath(args.root))
        adapter(data, set(envelope["checks"]), root, envelope["diagnostics"], errors)
    envelope["diagnostics"].sort(key=lambda item: (item["check"], item["path"], item["message"], item["line"]))
    envelope["complete"] = not errors
    if errors:
        envelope["errors"] = list(dict.fromkeys(errors))
    return envelope


def main(argv=None):
    arguments = sys.argv[1:] if argv is None else argv
    parser = argparse.ArgumentParser(description="Compare static diagnostic snapshots without a quality verdict.")
    if arguments and arguments[0] == "normalize":
        parser.add_argument("source", choices=("go-analysis", "golangci-lint"))
        parser.add_argument("input")
        parser.add_argument("--revision", required=True)
        parser.add_argument("--config", required=True)
        scope = parser.add_mutually_exclusive_group(required=True)
        scope.add_argument("--scope")
        scope.add_argument("--package", action="append")
        parser.add_argument("--check", action="append", required=True)
        parser.add_argument("--root", default=".")
        parser.add_argument("--complete", action="store_true")
        parser.add_argument("--error", action="append")
        output = normalize(parser.parse_args(arguments[1:]))
        success = output["complete"]
    else:
        parser.add_argument("base")
        parser.add_argument("current")
        args = parser.parse_args(arguments)
        output = delta(args.base, args.current)
        success = output["status"] == "comparable"
    print(json.dumps(output, indent=2))
    return 0 if success else 1


if __name__ == "__main__":
    sys.exit(main())
