"""Black-box CLI acceptance tests for diagnostic quality reports."""

import copy
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().with_name("quality_delta.py")


def diagnostic(check, path, message, line=None):
    item = {"check": check, "path": path, "message": message}
    if line is not None:
        item["line"] = line
    return item


def record(check, path, message, count):
    return {"check": check, "path": path, "message": message, "count": count}


def report(diagnostics, revision="baseline", **overrides):
    data = {
        "schema_version": 1,
        "source": "go-analysis",
        "revision": revision,
        "scope": ["example.com/orders", "example.com/shipments"],
        "config": "policy-v1",
        "checks": ["forbiddenapi", "redundantcheck"],
        "complete": True,
        "diagnostics": diagnostics,
    }
    data.update(overrides)
    return data


class QualityDeltaCLI(unittest.TestCase):
    def compare(self, baseline, current):
        with tempfile.TemporaryDirectory() as directory:
            base_path = Path(directory) / "baseline.json"
            current_path = Path(directory) / "current.json"
            for path, payload in ((base_path, baseline), (current_path, current)):
                path.write_text(
                    payload if isinstance(payload, str) else json.dumps(payload),
                    encoding="utf-8",
                )
            return self.invoke(str(base_path), str(current_path))

    def invoke(self, *arguments, stdin=None):
        completed = subprocess.run(
            [sys.executable, str(SCRIPT), *arguments],
            input=stdin,
            capture_output=True,
            text=True,
            check=False,
        )
        try:
            output = json.loads(completed.stdout)
        except json.JSONDecodeError as error:
            self.fail(
                f"quality_delta {' '.join(arguments)} emitted invalid JSON: {error}; "
                f"exit={completed.returncode}, stdout={completed.stdout!r}, "
                f"stderr={completed.stderr!r}"
            )
        return completed, output

    def assert_incomparable(self, baseline, current):
        completed, output = self.compare(baseline, current)
        self.assertNotEqual(completed.returncode, 0, output)
        self.assertEqual(output["status"], "incomparable")
        self.assertTrue(output["reasons"], output)
        # No report may claim findings resolved by a failed or incompatible scan.
        for key in ("added", "removed", "unchanged"):
            self.assertEqual(output[key], [], (key, output))

    def test_multiset_delta_with_line_shifts(self):
        baseline = report(
            [
                diagnostic("forbiddenapi", "orders/a.go", "call forbidden", 4),
                diagnostic("forbiddenapi", "orders/a.go", "call forbidden", 12),
                diagnostic("redundantcheck", "shipments/b.go", "same condition", 8),
                diagnostic("forbiddenapi", "shipments/old.go", "old call", 10),
            ]
        )
        current = report(
            [
                diagnostic("forbiddenapi", "orders/a.go", "call forbidden", 20),
                diagnostic("forbiddenapi", "orders/a.go", "call forbidden", 28),
                diagnostic("forbiddenapi", "orders/a.go", "call forbidden", 40),
                diagnostic("redundantcheck", "shipments/b.go", "same condition"),
                diagnostic("forbiddenapi", "shipments/new.go", "new call", 10),
            ],
            revision="current",
        )
        completed, output = self.compare(baseline, current)
        self.assertEqual(completed.returncode, 0, (output, completed.stderr))
        self.assertEqual(output["status"], "comparable")
        self.assertCountEqual(
            output["added"],
            [
                record("forbiddenapi", "orders/a.go", "call forbidden", 1),
                record("forbiddenapi", "shipments/new.go", "new call", 1),
            ],
        )
        self.assertEqual(
            output["removed"],
            [record("forbiddenapi", "shipments/old.go", "old call", 1)],
        )
        self.assertCountEqual(
            output["unchanged"],
            [
                record("forbiddenapi", "orders/a.go", "call forbidden", 2),
                record("redundantcheck", "shipments/b.go", "same condition", 1),
            ],
        )

    def test_complete_empty_scan_is_comparable(self):
        baseline = report([diagnostic("forbiddenapi", "orders/a.go", "call", 8)])
        current = report([], revision="current")
        completed, output = self.compare(baseline, current)
        self.assertEqual(completed.returncode, 0, (output, completed.stderr))
        self.assertEqual(output["status"], "comparable")
        self.assertEqual(output["removed"], [record("forbiddenapi", "orders/a.go", "call", 1)])
        self.assertEqual(output["added"], [])
        self.assertEqual(output["unchanged"], [])

    def test_failed_scan_cannot_resolve_baseline_diagnostics(self):
        baseline = report([diagnostic("forbiddenapi", "orders/a.go", "call", 8)])
        failure = report(
            [], revision="current", complete=False, errors=["orders: package load failed"]
        )
        self.assert_incomparable(baseline, failure)
        self.assert_incomparable(failure, report([], revision="future"))

    def test_incompatible_scope_policy_or_checks(self):
        baseline = report([diagnostic("redundantcheck", "orders/a.go", "condition")])
        for label, overrides in (
            ("package scope", {"scope": ["example.com/orders"]}),
            ("string scope", {"scope": "./..."}),
            ("configuration", {"config": "policy-v2"}),
            ("missing declared analyzer", {"checks": ["forbiddenapi"]}),
            ("extra declared analyzer", {"checks": ["forbiddenapi", "redundantcheck", "trivialwrapper"]}),
        ):
            with self.subTest(label=label):
                self.assert_incomparable(
                    baseline, report([], revision="current", **overrides)
                )

    def test_malformed_reports_are_incomparable(self):
        baseline = report([diagnostic("forbiddenapi", "orders/a.go", "call", 8)])
        invalid = {
            "malformed JSON": '{"schema_version":',
            "unsupported schema": report([], schema_version=2),
            "nonboolean complete": report([], complete="true"),
            "nonarray diagnostics": report(None),
            "undeclared check": report([diagnostic("undeclared", "orders/a.go", "call")]),
            "absolute path": report([diagnostic("forbiddenapi", "/orders/a.go", "call")]),
            "path escapes root": report([diagnostic("forbiddenapi", "../orders/a.go", "call")]),
            "empty path": report([diagnostic("forbiddenapi", "", "call")]),
        }
        missing_checks = copy.deepcopy(baseline)
        del missing_checks["checks"]
        invalid["missing checks"] = missing_checks
        for label, current in invalid.items():
            with self.subTest(label=label):
                self.assert_incomparable(baseline, current)

    def test_empty_declared_checks_or_package_scope_are_incomparable(self):
        # Equal metadata on both sides does not establish any checked scope
        # if either the check list or the list of packages is empty.
        for label, overrides in (
            ("no declared checks", {"checks": []}),
            ("no packages", {"scope": []}),
        ):
            with self.subTest(label=label):
                self.assert_incomparable(
                    report([], **overrides),
                    report([], revision="current", **overrides),
                )

        completed, output = self.compare(report([]), report([], revision="current"))
        self.assertEqual(completed.returncode, 0, (completed.stderr, output))
        self.assertEqual(output["status"], "comparable")
        for key in ("added", "removed", "unchanged"):
            self.assertEqual(output[key], [])

    def normalize(
        self, source, payload, *extra, complete=True, revision="candidate",
        check="forbiddenapi",
    ):
        args = [
            "normalize", source, "-", "--revision", revision,
            "--config", "policy-v1", "--scope", "./...",
            "--check", check, *extra,
        ]
        if complete:
            args.append("--complete")
        return self.invoke(*args, stdin=json.dumps(payload))

    def test_normalize_go_analysis_paths_and_diagnostics(self):
        with tempfile.TemporaryDirectory() as directory:
            absolute_path = str(Path(directory) / "orders" / "main.go")
            payload = {
                "example.com/orders": {
                    "forbiddenapi": [
                        {"posn": f"{absolute_path}:17:9", "message": "call forbidden"}
                    ]
                }
            }
            completed, output = self.normalize("go-analysis", payload, "--root", directory)
        self.assertEqual(completed.returncode, 0, (completed.stderr, output))
        self.assertEqual(output["schema_version"], 1)
        self.assertEqual(output["source"], "go-analysis")
        self.assertEqual(output["revision"], "candidate")
        self.assertEqual(output["scope"], "./...")
        self.assertEqual(output["config"], "policy-v1")
        self.assertEqual(output["checks"], ["forbiddenapi"])
        self.assertIs(output["complete"], True)
        self.assertEqual(
            output["diagnostics"], [diagnostic("forbiddenapi", "orders/main.go", "call forbidden", 17)]
        )

    def test_normalize_go_analysis_merges_package_variants_without_losing_multiplicity(self):
        first = {"posn": "orders/main.go:17:9", "message": "call forbidden"}
        second = {"posn": "orders/main.go:17:20", "message": "call forbidden"}
        baseline_raw = {
            "example.com/orders": {"forbiddenapi": [first, first, second]}
        }
        current_raw = {
            "example.com/orders": {"forbiddenapi": [first, second]},
            "example.com/orders [example.com/orders.test]": {
                "forbiddenapi": [first, first, second]
            },
        }
        # Within one variant, the repeated position is significant. Across
        # variants, the same occurrence is not a new diagnostic. Two distinct
        # columns on a line must also survive as independent occurrences.
        expected = [diagnostic("forbiddenapi", "orders/main.go", "call forbidden", 17)] * 3
        base_process, baseline = self.normalize(
            "go-analysis", baseline_raw, revision="baseline"
        )
        current_process, current = self.normalize(
            "go-analysis", current_raw, revision="current"
        )
        self.assertEqual(base_process.returncode, 0, (base_process.stderr, baseline))
        self.assertEqual(current_process.returncode, 0, (current_process.stderr, current))
        self.assertCountEqual(baseline["diagnostics"], expected)
        self.assertCountEqual(current["diagnostics"], expected)

        completed, output = self.compare(baseline, current)
        self.assertEqual(completed.returncode, 0, (completed.stderr, output))
        self.assertEqual(output["status"], "comparable")
        self.assertEqual(output["added"], [])
        self.assertEqual(output["removed"], [])
        self.assertEqual(
            output["unchanged"],
            [record("forbiddenapi", "orders/main.go", "call forbidden", 3)],
        )

    def test_normalize_go_analysis_failure_overrides_complete(self):
        payload = {
            "example.com/orders": {"forbiddenapi": {"error": "package load failed"}}
        }
        completed, output = self.normalize("go-analysis", payload)
        self.assertNotEqual(completed.returncode, 0, output)
        self.assertIs(output["complete"], False)
        self.assertTrue(output.get("errors"), output)

    def test_normalize_requires_explicit_complete(self):
        completed, output = self.normalize(
            "go-analysis", {"example.com/orders": {"forbiddenapi": []}}, complete=False
        )
        self.assertNotEqual(completed.returncode, 0, output)
        self.assertIs(output["complete"], False)

    def test_normalize_golangci_lint_diagnostic(self):
        payload = {
            "Issues": [
                {
                    "FromLinter": "forbiddenapi",
                    "Text": "call forbidden",
                    "Pos": {"Filename": "orders/main.go", "Line": 21, "Column": 5},
                }
            ],
            "Report": {
                "Linters": [{"Name": "forbiddenapi", "Enabled": True}],
                "IsPartial": False,
            },
        }
        completed, output = self.normalize("golangci-lint", payload)
        self.assertEqual(completed.returncode, 0, (completed.stderr, output))
        self.assertEqual(output["source"], "golangci-lint")
        self.assertIs(output["complete"], True)
        self.assertEqual(
            output["diagnostics"], [diagnostic("forbiddenapi", "orders/main.go", "call forbidden", 21)]
        )

    def test_normalize_golangci_lint_rejects_disabled_omitted_or_partial_checks(self):
        enabled_govet = {"Name": "govet", "Enabled": True}
        enabled_other = {"Name": "staticcheck", "Enabled": True}
        disabled_govet = {"Name": "govet", "Enabled": False}
        for label, native_report in (
            ("declared check disabled", {"Linters": [disabled_govet, enabled_other], "IsPartial": False}),
            ("declared check omitted", {"Linters": [enabled_other], "IsPartial": False}),
            ("native partial report", {"Linters": [enabled_govet], "IsPartial": True}),
        ):
            with self.subTest(label=label):
                completed, output = self.normalize(
                    "golangci-lint", {"Issues": [], "Report": native_report}, check="govet"
                )
                self.assertNotEqual(completed.returncode, 0, output)
                self.assertIs(output["complete"], False)

        completed, output = self.normalize(
            "golangci-lint",
            {"Issues": [], "Report": {"Linters": [enabled_govet], "IsPartial": False}},
            check="govet",
        )
        self.assertEqual(completed.returncode, 0, (completed.stderr, output))
        self.assertIs(output["complete"], True)
        self.assertEqual(output["checks"], ["govet"])
        self.assertEqual(output["diagnostics"], [])


if __name__ == "__main__":
    unittest.main()
