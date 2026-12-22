# Slopcheck: Go analyzers and protobuf reservation check

Slopcheck is a Go 1.25+ tool built on `go/analysis`. It reports advisory syntactic and type-aware findings for review. Build it separately from the target project's Go module.

## Build and install

Build and test from the `slopcheck` repository root.

```sh
go build -tags protolegacy -o ./slopcheck ./cmd/slopcheck
./slopcheck version
go test -tags protolegacy ./...
```

The protobuf runtime's `protolegacy` tag enables valid legacy MessageSet descriptors in full dependency sets. Without the tag, unsupported MessageSet input produces an unknown outcome.

To install the approved local build with explicit authorization, set the build output to a directory on `PATH`, such as `~/.local/bin/slopcheck`. Once a release tag is available, install that version by replacing `vX.Y.Z` with the published tag.

```sh
go install -tags protolegacy github.com/jaguellz/slopcheck/cmd/slopcheck@vX.Y.Z
```

`slopcheck version` reports the Go module version embedded in the binary, or `(devel)` when there is no version. It also prints the VCS revision and modified status when Go recorded them.

For target-project checks, use the approved executable on `PATH`. Verify its location with `command -v slopcheck`, its version with `slopcheck version`, and its build settings with `go version -m "$(command -v slopcheck)"`. Run it from the target Go module with that module's normal build environment and package patterns.

```sh
slopcheck ./...
slopcheck -json ./...
slopcheck help
slopcheck help repeatedfetch
```

The Go analyzers use the standard `multichecker` driver. With the pinned driver, findings in text mode result in exit status 3; JSON mode can return 0 while reporting findings, and JSON may also contain analyzer errors. Do not use the exit code alone to determine whether analysis succeeded or whether there are findings: inspect the actual report, stderr, and package load status. Inspect findings in their actual context before deciding on changes. The `analyzers.All()` entry point returns fresh analyzer instances for other `go/analysis` drivers. Each instance has its own flags.

## Rules

Production rules report in source files other than `_test.go`; test rules report only in `_test.go`. All checks operate on the files in a single analyzed package and its Go type information, with no cross-package control or data flow analysis.

| Analyzer | Detection | Flags |
| --- | --- | --- |
| `trivialwrapper` | Unexported standalone function consisting only of a returned call or call statement, forwarding each parameter identifier in declaration order without changing variadic expansion, with a direct callee or simple receiver/type selector and no factory call or other evaluated receiver expression. Excludes `init`, `main`, self-calls and conversions. | None |
| `singleuseinterface` | Unexported package-level defined interface with exactly one explicit type-name reference in the analyzed package. Does not count implicit interface satisfaction as a reference. | None |
| `overengineeredhelper` | Unexported standalone helper with one to three top-level statements, exactly one explicit reference that is a direct call, and no self-call. Excludes trivial wrappers. A short helper may still be a valuable abstraction. | None |
| `structuralduplicate` | The same formatted body in distinct function or method declarations, each with at least three top-level statements. Reports the later declaration. | None |
| `redundantcheck` | Immediately nested `if` as the outer body's first statement, with no inner initializer and an identical simple Boolean identifier, negated Boolean identifier, or identifier comparison with the predeclared `nil`. Identifiers must resolve to the same objects; nil comparison direction may be swapped. | None |
| `duplicatevalidation` | Repeated calls to configured validation symbols in the same block, using identical simple argument identifiers or literal spellings. | `symbols` |
| `repeatedfetch` | The same narrow call pattern for configured data-fetch symbols. | `symbols` |
| `repeatedread` | Repeated configured read with the same receiver and simple arguments, including a read reached through one direct same-package method call. Reports the later read or the helper invocation. | `reads`, optional `barriers` |
| `dbcallinloop` | Once per configured database call inside a `for` or `range` body. A function literal starts its own loop context. | `symbols` |
| `mixedclientaccess` | Direct calls to both members of a configured wrapper/raw pair in the same function or method body, including a function literal used directly as a package-level variable initializer. Reports the second distinct access once per pair in each body and excludes nested function literals. | `wrappers`, `raw` |
| `redundantrequestvalidation` | Configured handler calls a configured validator directly on its own named parameter, as `req.Validate()` or `Validate(req)`. Matches the parameter's declaration and excludes nested function literals. | `handlers`, `validators` |
| `txexternalcall` | Configured external call lexically in an inline function argument of a configured transaction call, excluding deeper anonymous function bodies. | `transactions`, `external` |
| `lockexternalcall` | Configured synchronous external call after `sync.Mutex.Lock` or `sync.RWMutex.Lock` in the same block, before a matching unlock. | `symbols` |
| `domainconstant` | Direct string literal assigned to or explicitly converted to a configured named string type when a package-level constant of that same type and value exists in the defining or current package. Only accessible exported constants from the defining package are considered when it differs from the current package. Constant declarations are excluded. | `types` |
| `forbiddenapi` | Direct invocation of an explicitly configured function or method symbol. | `symbols` |
| `handlercomplexity` | Configured function or method with more than the configured number of branches. Each `if`, `for`, `range`, non-default switch case, or non-default select clause counts once; nested anonymous functions are excluded. | `symbols`, `limit` (default 5) |
| `testassertself` | Configured assertion invocation whose second and third arguments (after `t`) are the same identifier or literal spelling. | `symbols` |
| `testfixtureerror` | Explicit assignment of a call's result to `_` in a test file when the discarded result type is assignable to `error`; supports single and tuple result assignments and variable declarations. | None |
| `testsetupcomplexity` | Test function with control-flow nesting exceeding the configured limit. Counts nested `if`, `for`, `range`, `switch`, type switch and `select`; nested anonymous functions are excluded. | `limit` (default 2) |
| `testduplicate` | The same formatted body in distinct test functions with at least three top-level statements. Reports the later declaration. | None |
| `testmanualparallelism` | A `go func() { … }()` statement directly in a `for` or `range` body of a test function or its literal `testing.T.Run` callback. The launched literal must call a `testing.T` method and `sync.WaitGroup.Done` in its own body. Reports at `go`. | None |
| `testlifecycle` | Test function contains a configured trigger call but no call to any configured required lifecycle symbol in its body (including nested literals). | `trigger`, `required` |
| `testforbiddenapi` | Direct invocation of an explicitly configured function or method symbol in a test file. | `symbols` |

A test function means a standalone Go test entry point (`Test...`, one `*testing.T` parameter, no results, no type parameters). `testassertself`, `testfixtureerror`, and `testforbiddenapi` also inspect helper functions and package initialization in `_test.go` files.

## Configuration

The standard driver prefixes rule flags with their analyzer name. All lists are comma-separated, with surrounding whitespace ignored. Unconfigured symbol-dependent rules are inactive. Rules with two symbol lists require both except for `repeatedread`, which needs only `reads`. The limits report only when strictly exceeded.

`mixedclientaccess` pairs wrapper and raw symbols by list position. Supply both lists with the same number of entries. A missing list, an empty entry, a pair with identical trimmed symbols or a repeated pair yields an analyzer error. Both empty flag values leave the rule inactive.

Configure exact Go declaration identities, not import aliases, bare spellings, glob patterns, prefixes, or substring matches. Use:

- `example.com/project/validation.Check` for a package function.
- `example.com/project/store.Repository.Get` for a method of a named type or interface. The receiver's package and declaration type identify the method; pointer and value receivers have the same dotted notation. The Go `types.Func.FullName()` representation is also accepted (for example `(*example.com/project/store.Repository).Get`). Interface calls identify the declared interface method, not a dynamically resolved implementation.
- `example.com/project/model.Status` for a named string type.

Example invocation (illustrative declaration names; substitute your actual package paths and symbols):

```sh
slopcheck \
  -duplicatevalidation.symbols=example.com/project/validation.Check \
  -repeatedfetch.symbols=example.com/project/store.Repository.Get \
  -repeatedread.reads=example.com/project/store.Repository.Get \
  -repeatedread.barriers=example.com/project/store.Repository.Save,sync.Mutex.Lock,sync.Mutex.Unlock \
  -lockexternalcall.symbols=example.com/project/backend.Client.Fetch \
  -dbcallinloop.symbols=example.com/project/store.Repository.Get \
  -mixedclientaccess.wrappers=example.com/project/backend.Wrapper.Fetch \
  -mixedclientaccess.raw=example.com/project/backend.Client.Fetch \
  -redundantrequestvalidation.handlers=example.com/project/api.Handler.Handle \
  -redundantrequestvalidation.validators=example.com/project/api.Request.Validate \
  -txexternalcall.transactions=example.com/project/store.WithTx \
  -txexternalcall.external=example.com/project/backend.Client.Fetch \
  -domainconstant.types=example.com/project/model.Status \
  -forbiddenapi.symbols=example.com/project/legacy.Call \
  -handlercomplexity.symbols=example.com/project/api.Handler.Handle \
  -handlercomplexity.limit=4 \
  -testassertself.symbols=github.com/stretchr/testify/require.Equal \
  -testsetupcomplexity.limit=2 \
  -testlifecycle.trigger=example.com/project/fixture.Start \
  -testlifecycle.required=example.com/project/fixture.Stop \
  -testforbiddenapi.symbols=example.com/project/fixture.UnsafeSetup \
  ./...
```

Add `-json` to capture these diagnostics for the [static diagnostic delta](report/README.md). Normalize the base and current captures with the same check list, flags, package scope and tool version. Include each enabled analyzer in the normalizer's `--check` flags. An analyzer configuration error makes the capture incomplete.

## Limits and review guidance

- All Go analyzer findings are advisory, including rules with explicit policy configuration. No rule emits a suggested fix. There is no service-specific default symbol catalogue.
- `duplicatevalidation` and `repeatedfetch` compare only direct block expressions, assignment and declaration initializers, returns, and immediate `if` initializers/conditions. They do not cross nested blocks, callbacks or distinct receivers, and generic calls must have identical actual type arguments. Arguments must be identifiers resolving to the same typed objects or identical literal spellings; matched method receivers must be the same identifier or simple field-selector chain. A repeated call may be intentional; the check does not model mutation, side effects, retries, invalidation, distinct events, or required multiplicity.
- `repeatedread` compares the typed callee, receiver and all simple arguments, including field chains and context arguments. Earlier reads carry into `if` and `switch` branches independently. A direct read in the caller can match a later read inside one directly called same-package method that forwards its parameters. Reads from the method do not propagate back to the caller. The rule skips generic calls and reads in `if` initializers.
- Retry guards cover a retry in an error branch and a retry after a terminating success branch such as `if err == nil { return result }`. Other retry patterns may still produce findings. Barriers are opt-in. Configure writes or synchronization calls in `repeatedread.barriers` to clear prior reads. To clear reads on both mutex operations, list both `sync.Mutex.Lock` and `sync.Mutex.Unlock` explicitly. A finding neither proves that reuse is safe nor establishes a SQL query count. Check freshness and side effects before reusing data.
- `lockexternalcall` tracks mutex identifiers and field chains. It checks expression statements, assignments, returns and the right side of an `if` initializer assignment, such as `if err := client.Set(ctx, key); err != nil { … }`. A deferred unlock keeps the lock active. A possible matching unlock in a nested statement ends tracking. Each block starts independently, including a goroutine literal with its own lock. The rule skips external calls in `go` and `defer` statements and does not resolve aliases, helper calls, read locks or control-flow paths.
- Database, mixed client access and request validation findings use typed declaration identities and lexical call sites. Database findings leave batching and required call frequency for review. Client findings can combine calls in different branches and ignore access through function values. Request validation findings leave middleware guarantees for review and recognize direct parameter use only.
- Manual test parallelism looks for both typed calls in the launched literal, including deferred `Done` calls. Helper calls and nested literals do not supply that evidence. `t.Parallel()` subtests without the goroutine pattern stay quiet.
- Wrapper and use-count rules do not account for reflection, external references outside the package, generated registration, build variants, or the design value of abstractions. Duplicate-body rules use normalized source formatting rather than proving semantic equivalence or renaming variables.
- Transaction, lifecycle and forbidden-API rules do not follow function values, indirect calls or interprocedural call graphs. Transactions are recognized through literal callback arguments only. Lifecycle detection is lexical presence, not ordering, frequency, reachability or cleanup on every path. An absent finding does not establish safety or correctness.
- Domain constant matching covers explicit conversions, assignment statements and variable declarations with direct string literals, not arbitrary expression flows, returns, function arguments, composite literal fields or computed strings. Existing matching constants must already have that exact named type; the tool never invents a domain value.
- Complexity rules are simple, documented measurements, not evidence that a function violates a business contract or needs refactoring. The tool does not identify specific business semantics from unconfigured function names.

## Mandatory protobuf production-compatibility checks

When a task changes `.proto` files, run both the repository-configured Buf breaking check against every verified applicable production baseline and the separate `prematurereserved` rule (`proto-reserved` subcommand). These are mandatory contract checks, not advisory Go analysis or alternatives to one another. The production baseline is the actual deployed Git revision, not the base branch, current remote HEAD, an arbitrary tag, the task branch or an earlier intermediate revision. Use additional verified previously deployed revisions to establish historical field publication.

Use the repository's authorized Buf tool and configuration. Materialize each verified Git revision independently with its own proto sources, configuration and resolved dependencies. Do not use CURRENT vendor/import files to construct historical snapshots, guess a breaking category, alter Buf configuration, or install or update tooling to bypass an unavailable check. `proto-reserved` accepts binary `google.protobuf.FileDescriptorSet` files produced by `buf build --as-file-descriptor-set`, including dependencies, not source text, a JSON descriptor, or generated Go types. The caller establishes and records provenance, completeness and the applicable baselines; the command cannot verify that a descriptor was built from a deployed Git revision.

For compatibility, compare the exact current and production Buf workspaces with their module partitions and import metadata intact. If using native Buf images instead, retain that metadata and match the corresponding modules; plain descriptor sets are only for the custom reservation check and must not be used as flattened comparators for multi-module workspaces. Include every affected module, including removed modules, rather than limiting comparison to surviving current sources. If the native comparison scope cannot be established, report an unknown check outcome.

For example, using complete Buf inputs from a verified current workspace (`CURRENT_INPUT`), applicable production workspace (`BASELINE_INPUT`) and additional historically deployed workspace (`HISTORY_INPUT`), with descriptor output paths outside the source trees:

```sh
buf breaking "$CURRENT_INPUT" --against "$BASELINE_INPUT"
buf build "$CURRENT_INPUT" --as-file-descriptor-set -o "$CURRENT_FDS"
buf build "$BASELINE_INPUT" --as-file-descriptor-set -o "$BASELINE_FDS"
buf build "$HISTORY_INPUT" --as-file-descriptor-set -o "$HISTORY_FDS"
slopcheck proto-reserved \
  --current "$CURRENT_FDS" \
  --baseline "$BASELINE_FDS" \
  --history "$HISTORY_FDS" \
  --file exact/module-relative/path.proto
```

Repeat `buf breaking` for each applicable production baseline, using the current repository's configured breaking category (no `--limit-to-input-files`, so removed files are still checked). Pass all applicable baseline descriptors as repeatable `--baseline`, and additional verified historic production descriptors as optional repeatable `--history`. If production history is verified absent, there is no Buf breaking baseline; record that fact (not a successful comparison), build the current descriptor set, and use `--no-production-history` instead of both production input flags:

```sh
slopcheck proto-reserved \
  --current "$CURRENT_FDS" \
  --no-production-history \
  --file exact/module-relative/path.proto
```

`--file` is required and repeatable. Supply the exact `FileDescriptorProto.name` of each surviving modified or new proto file in the current descriptor set, mapping the source paths using the repository's Buf roots and generated descriptor names. Never guess by suffix or include unrelated imports merely because they are in the descriptor set. If all affected files have been removed, record the reservation check as not applicable (no current file scope); the Buf check still runs against the full applicable production baselines. An ambiguous file mapping or unavailable production/dependency evidence is an unknown check outcome, not `--no-production-history` or a pass.

The check considers reserved identifiers and field-number ranges of messages (including nested messages), keyed by fully qualified protobuf message name so file moves do not change their identity. The rule compares ordinary declared message fields, including the authored map field but not synthetic map-entry key/value fields or reservations; enum reservations and extension declarations are outside its scope. A reserved name or number is allowed if the same message contained the corresponding actual field in any supplied baseline or historic production descriptor, or if it was already reserved in an applicable baseline. Reservations only in an inactive historical revision do not authorize a new reservation for a never-published field. A message with no production counterpart cannot have a previously published field. Numeric range checks reject holes without enumerating field numbers and support the inclusive protobuf maximum of 536870911. The input validator rejects ordinary field declarations using implementation-reserved numbers 19000–19999; legal reservation ranges may cross those numbers.

```sh
slopcheck proto-reserved --help
```

Exit 0 means no violations in the selected current files (or help was requested). Exit 1 reports deterministic findings to stdout, e.g. `path.proto: pkg.Message: premature reserved name "draft"` or `path.proto: pkg.Message: premature reserved numbers 3 to 5`; range endpoints are inclusive and a singleton is shown as `numbers 3`. Exit 2 means an unknown outcome (invalid arguments, missing or malformed descriptor inputs, invalid or duplicate descriptor identities, or invalid scope). Do not interpret an unknown result as clean. No files are fixed or generated by this subcommand. The Go analyzer CLI and exit conventions remain unchanged.
