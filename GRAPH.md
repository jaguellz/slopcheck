# Tracing possible I/O with `slopcheck graph`

Run the prototype from a Go module. Supply the entry's full import path,
receiver type and method, then list every package pattern you want to explore.

```sh
slopcheck graph -entry example.org/shop/internal/api.Handler.List \
  -resource products -depth 32 -loaders \
  ./internal/api ./internal/catalog/... ./internal/store/...
```

The graph follows calls through the typed Go syntax trees of the roots loaded
by `packages.Load`. Include intermediate packages and generated clients where
relevant. Omit `-resource products` to see operations on other resources too.
Use `-depth` to bound traversal.

## Loader selection

With `-loaders`, the graph assumes one instance of each fully qualified
loader type per aggregation. It treats a selected `Load` and a lazy
`GetResult` on that loader as paths to one producer. Distinct operation
call sites remain separate. The graph suppresses the generic dispatcher
when showing inferred loader paths.

Registration alone does not establish that a loader runs. If a loader escapes
the code the graph can follow, its selection is inferred. Check runtime
behavior when an aggregation creates multiple instances of the same type.

## Reading the JSON

- `entry` identifies the starting function or method.
- Each item in `operations` gives the `kind`, `resource`, `action` and source
  `site` of a possible operation. Follow its `path` through the call edges.
  Each edge records `from`, `to`, `kind` and `site`.
- `boundaries` lists up to 100 calls where traversal stops, using the same
  edge fields. An unclassified call alone gives no evidence of I/O.
- Check `limitations` for gaps before interpreting an empty result.

For example, two loaders might both reach a single `Selectx` call built with
`.From(productsTable)`, where `productsTable` is the constant `"products"`.
Compare the operation sites and paths. Two paths to that site indicate a
shared query location. Even two distinct sites leave the number of queries
executed per request unknown.

Recognition covers SQL literals and selected builder patterns, generated
gRPC clients using `Invoke`, Redis calls identified by declared type, and
`net/http` calls. Dynamic SQL, unresolved dispatch and omitted packages can
hide operations. Use a runtime trace to confirm which paths ran and how often.
