# Static diagnostic delta

`quality_delta.py` is a Python 3 standard-library utility. It compares two static diagnostic snapshots; it does not run linters, decide whether a change is acceptable, or replace repository verification. No installation, additional default CI job, or extra lint invocation is required.

```sh
python3 quality_delta.py base.json current.json
```

Each snapshot uses this normalized JSON envelope:

```json
{
  "schema_version": 1,
  "source": "go-analysis",
  "revision": "frozen-input-id",
  "scope": "./...",
  "config": "configuration-id",
  "checks": ["examplecheck"],
  "complete": true,
  "diagnostics": [
    {"check": "examplecheck", "path": "internal/example.go", "message": "example diagnostic", "line": 17}
  ]
}
```

`source`, `revision`, `config`, and each check are nonempty strings. `scope` is a nonempty string or a nonempty sorted array of nonempty package strings. `checks` is a nonempty array compared as a set. `config` identifies the effective tool/version, configuration, flags and relevant build environment, not just a file name. `revision` identifies the actual captured input, including dirty or untracked changes if relevant. Both captures must have matching source, config, scope and check set; their revisions may differ. Each diagnostic must have a declared check, a safe project-relative path, a string message and, if present, a positive integer line. An optional `errors` array records failures and makes the snapshot incomparable when nonempty. An explicit boolean `complete: true` is required.

Comparable input produces `status: "comparable"`, `reasons: []` and the `added`, `removed` and `unchanged` arrays of records `{check, path, message, count}`. Identity is the check, canonical project-relative path and exact message, not the line. For each identity, common multiplicity is unchanged and the excess is added or unmatched/removed. A line move therefore preserves identity; an identical message repeated several times cannot identify exactly which occurrence disappeared. Unmatched/removed does not establish that a problem was fixed. Paths renamed between captures also lose identity.

Incompatible metadata, incomplete snapshots, malformed input, and undeclared diagnostics produce `status: "incomparable"`, explicit reasons and three empty result arrays. Reasons omit raw capture errors and malformed values. Exit status is 0 for comparable evidence (even with added diagnostics) and 1 for incomparable evidence. An invalid command line has the usual `argparse` error exit. Neither outcome is a quality verdict.

## Normalizing captured reports

Use raw reports from authorized existing checks, with stdout and stderr kept separate. Keep the actual process status, selected packages, tool versions, flags and config identity with the capture. Only assert `--complete` after verifying that the selected checks finished for the selected scope, that the raw JSON is the intended tool report, and that no package loading, skipped check, tool execution or capture failure occurred. Some tools use nonzero exit statuses to report findings: use the installed tool's documented status semantics and actual logs, not a blanket assumption that nonzero means incomplete or that zero means complete.

Examples operate on already captured local reports:

```sh
python3 quality_delta.py normalize go-analysis analysis.json \
  --revision BASE_ID --config ANALYSIS_CONFIG_ID --scope './...' \
  --check examplecheck --complete --root /path/to/project > base.json

python3 quality_delta.py normalize golangci-lint lint.json \
  --revision CURRENT_ID --config LINT_CONFIG_ID --scope './...' \
  --check govet --check staticcheck --complete --root /path/to/project > lint-current.json
```

Repeat with the same source, scope, config, checks and normalizer version for the other revision. Supply `--check` once for each configured check, not just checks with findings. Instead of `--scope`, supply `--package` once per included package to use a sorted package list. `--root` defaults to the current directory. The adapter accepts safe paths already relative to the project or absolute paths inside this root, converted lexically to safe project-relative paths. It does not read the diagnostic's referenced file or guess paths for ambiguous package-relative positions. Input `-` reads JSON from stdin.

The normalizer supports these explicit raw JSON forms:

* `go-analysis`: a package map of analyzer names to arrays of objects with string `posn` (`path:line:column` or `path:line`) and `message`. An analyzer object such as `{"error":"failed"}`, an invalid package entry, or an unknown analyzer marks the capture incomplete. `{}` is a valid empty diagnostic map only with verified completion. Production findings may repeat in base and test package variants; for each physical identity (check, normalized path, exact message, line and column), normalization retains the maximum multiplicity within a single package entry instead of summing variants. Distinct columns on the same line still count as distinct occurrences. A position without a column is distinct from one with a column. Snapshot comparison subsequently matches only check, path and message as described above.
* `golangci-lint`: the JSON envelope with `Issues` (array or null) and `Report` (object), where each issue supplies `FromLinter`, `Text` and `Pos` with `Filename` and positive integer `Line`. Nonempty error or warning fields in the envelope or report, `typecheck` issues, and true or non-boolean `IsPartial` or `Partial` flags in the envelope or report mark the capture incomplete. If `Report.Linters` is present, it must be an array of objects with unique nonempty `Name` values and optional boolean `Enabled` (absent means disabled); its enabled names must equal the declared check set. A disabled or missing declared check or an undeclared enabled check invalidates completion, even when there are no issues. If `Report.Linters` is absent, the tool provides no independently verifiable enabled-check metadata; completion relies on the caller's verified configuration, execution evidence and explicit `--complete`. Only this report shape is supported; other formatter versions need their own adapter.

Unknown diagnostics, malformed positions, unsafe paths, unrecognized JSON forms or missing/invalid raw output leave the snapshot incomplete. If a tool is unavailable, a check was skipped, stderr contains an error or completion cannot be verified, omit `--complete`; optionally specify `--error REASON` to mark an additional capture failure. The normalizer emits a JSON snapshot and exits nonzero for incomplete captured evidence. It keeps valid partial diagnostics but they cannot participate in a comparison. Do not fabricate an empty successful report for an unavailable tool, replace a failed report with `{}`, or run an unauthorized extra check to fill a gap.

Snapshots and deltas retain exact diagnostic messages and may contain repository-specific or sensitive text. Keep them with the local authorized task evidence, and do not publish or copy them into shared feedback without the appropriate scope and privacy review. The utility does not upload anything or preserve raw tool error text in snapshots.
