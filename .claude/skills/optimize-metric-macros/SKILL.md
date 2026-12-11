---
name: optimize-metric-macros
description: Rebuild Spectra's built-in metric macro dictionary using the SQL macro optimizer dev tool. Runs the optimizer, judges its proposal against the current catalog, gives its proposed abstractions meaningful names, adopts the dictionary when it beats what ships, rewrites built-in metrics, and validates exact expanded-SQL equivalence. Use when optimizing, rebuilding, or reorganizing the metric macro catalog.
---

# Optimize Spectra Metric Macros

## Objective

Rebuild Spectra's macro dictionary using the development-only SQL macro optimizer (`cmd/macroopt`).

The existing macro catalog has evolved incrementally during development. Its organization reflects historical implementation decisions, not necessarily the best possible abstractions across the entire metric corpus.

The optimizer discovers a better representation algorithmically. Your job is to interpret its output, give the generated abstractions meaningful names, decide whether the proposal beats the catalog that ships today, integrate it when it does, and validate the result.

**The objective is adopt-if-better: adopt the optimizer's proposed macro vocabulary as the new canonical dictionary when — and because — it beats today's catalog. This is a rebuild, not an incremental cleanup.**

**The reason you are in the loop is naming.** The optimizer emits provisional identifiers that carry no meaning; reading each generated abstraction and giving it a semantic name is the distinctive contribution of this workflow (§4). A provisional identifier in the shipped catalog is a failed run.

Spectra is pre-release. There is no requirement to preserve compatibility with historical macro definitions, names, invocation syntax, or previously persisted metric expressions.

The one non-negotiable correctness requirement is:

**Every built-in metric must produce exactly the same fully expanded SQL before and after the transformation.**

The other non-negotiable is determinism: two optimizer runs over the same corpus and configuration produce byte-identical manifests (no timestamps), which is what makes a pre-change manifest a usable baseline (§2, §7).

## 1. Understand the implementation

Before making changes, inspect:

- The existing macro catalog and its source of truth. The macro definitions are code in `internal/store`, not text rows: `ExpandMetricMacros` (`internal/store/metric_macros.go`) is the expansion pipeline, and the fragment/seed expanders beside it are the definitions.
- Built-in metric definitions and registration.
- The production macro expansion implementation (`store.ExpandMetricMacros`).
- The optimizer implementation (`src/cmd/macroopt` + `src/internal/macroopt`) and its invocation (§3).
- The optimizer's two outputs — the manifest JSON and the human report — and what each carries (§3).
- Existing tests covering macros and metric rendering.

Understand the actual syntax and behavior of macro definitions, parameter declarations, invocations, and nested expansion.

The database schema provides useful context:

The `metrics` table contains:

- `expr`: the macro-bearing expression displayed by the editor.
- `run_expr`: the fully expanded SQL.
- `origin`: the metric origin, including the built-in distinction.

The schema documents that `ExpandMetricMacros` writes the expanded representation at save time.

Use the actual production metric definitions and rendering pipeline. Do not construct an independent approximation of the metric corpus — the optimizer already loads every built-in metric through a private in-memory database and the production expansion pipeline, never your library database.

Do not assume that the schema fully describes the macro implementation. The production code is authoritative.

## 2. Capture the baseline

Before modifying any source files:

1. Confirm the committed catalog baseline is current: from `src/`, run `go test ./internal/macroopt -run TestTodayCatalogMatchesBaseline`. It pins `src/internal/macroopt/testdata/catalog_baseline.json` — every built-in metric's stored macro-form expression plus every macro definition's text — byte for byte. On a clean tree it passes; a failure means today's catalog is not what the record says, and that must be understood before anything else.
2. Run the optimizer once (§3) and keep its manifest unchanged. It carries every metric's fully expanded SQL (`metrics[].original`, the production expansion of `metrics[].seedExpr`) and the `representation` snapshot of today's catalog — the two sides of the baseline, captured through the pipeline rather than copied out of a possibly stale database.
3. Preserve both files throughout the operation.

Do not rely exclusively on `metrics.run_expr`: the corpus loader re-expands each seed expression and fails the run if the stored run form disagrees with a fresh expansion, so the manifest's `metrics[].original` is the expansion the pipeline actually produces.

The baseline is immutable for the duration of this operation. When the integration legitimately changes the catalog, re-capture the committed baseline deliberately — `go test ./internal/macroopt -run TestTodayCatalogMatchesBaseline -update` from `src/` — and explain the diff when committing: a change to that file IS a change to what ships (the same golden rule as any committed fixture).

## 3. Run the optimizer

From the repo root:

```sh
make macroopt ARGS='-o /tmp/macroopt/manifest.json -report /tmp/macroopt/report.txt'
```

The `macroopt` recipe in `src/Makefile` is commented READ-ONLY: it proposes, never edits. The equivalent direct invocation is `go run ./cmd/macroopt …` from `src/`.

Flags:

- `-o <path>` — manifest JSON output; default `<tmp>/macroopt/manifest.json`, `-` for stdout. A path inside the working tree warns (never fails).
- `-report <path>` — human report output; default stdout.
- Every `Config` field is a flag too — the full set, listed in the same order the report echoes (22): `-min-occ`, `-min-chars`, `-min-seed-tokens`, `-max-tokens`, `-min-fixed-tokens`, `-min-fixed-chars`, `-max-params`, `-max-arg-tokens`, `-window-span`, `-penalty`, `-min-net`, `-def-weight`, `-inv-weight`, `-arg-weight`, `-max-macros`, `-max-iterations`, `-max-candidates`, `-max-total-occurrences`, `-max-seeds`, `-max-seed-occurrences`, `-max-groups-per-seed`, `-max-residuals`. Each default is `DefaultConfig()`'s number. The three cost weights (`-def-weight`, `-inv-weight`, `-arg-weight`) multiply the definition, invocation and argument byte buckets inside the scoring model; `1` is exact identity, so the defaults score exactly as a run from before they existed and the manifest's bytes do not move, and the adoption headline — `savings vs today's catalog`, priced by `Measure` — is never weighted. With a weight other than `1`, the report's per-macro estimated-net and residual would-save figures are weighted points rather than bytes. Rather than copying those numbers here, use the two sources that are generated from the same registration table and therefore cannot drift: the tool's help output (`macroopt -h`: every flag with its default) and the report's effective-configuration block (the values this run actually used); a test pins every `Config` field to exactly one flag, so those two stay complete. Start with the defaults; do not experiment unless a run reveals a concrete problem.

The two outputs are different documents — do not confuse them:

- **The manifest (`-o`, JSON)** is the integration input: each proposed macro with its `definition`, `parameters`, `occurrences`, `estimatedNetSavings` and per-metric usage; each metric's `seedExpr`, `original` and `optimized` with every occurrence located; the run `stats`; the full `residuals` list; the `validation` result; and the `representation` snapshot (both catalogs priced by the same accounting, the savings against today, and the expanded-SQL reference). It is deterministic — identical corpus and configuration produce an identical file, so manifests from two runs can be diffed directly (§7).
- **The report (`-report`, human)** is for reading: the headline comparison against today's catalog, corpus statistics, the top-15 macros by usage, the top-15 by estimated savings, the residual reasons, `Validation: PASS/FAIL`, the runtime — the one line that changes from run to run — and two trailing configuration sections. The first is **`Effective configuration (reproduce a run with these flags)`**: one `-flag value` line per configuration flag, in registration order. It holds values only — no clock, no environment, no paths — so it is as deterministic as the manifest. It lives in the report, deliberately not in the manifest: the manifest's `config` snapshot is an 11-field struct inside the byte stream, and widening it to all 22 fields would change every manifest's bytes, which the byte-identity guarantee (§2, §7) forbids. The block is the reproduction record for the run — exactly the flag set §7's "same flags" re-runs. Immediately after it comes the second section, **`Configuration options vs today's catalog`** (the next bullet), and a `Manifest written to <path>` line follows when the manifest went to a file.
- **`Configuration options vs today's catalog`** pairs each of the same 22 flags with an analog derived from today's shipped macros and definitions — the same capture the headline prices — one row per flag: the option, its value (**this run's effective configuration**, the same numbers the block above lists), the analog, whether the value is `above`, `at` or `below` it, and the derivation spelled out so the number can be reproduced by hand. Where the catalog records no such number the row reads `not derivable` with the reason the report itself states; eight options are today — `-window-span`, `-def-weight`, `-inv-weight`, `-arg-weight`, `-max-candidates`, `-max-seeds`, `-max-groups-per-seed`, `-max-residuals` — and `TestNotDerivableOptionsArePinned` pins that set while `TestConfigAnalogsCoverEveryFlag` pins one row per flag. The section is values-only like the block above, and as deterministic as the manifest.

**Read that section as a calibration check, not trivia: it answers "is this default tuned to what today's catalog does, or wildly off?"** For a ceiling option (`max-*`), a default sitting far below its analog means the search is capped below structures today's catalog already contains, so the tool cannot rediscover them. Two live instances today: `-max-tokens` (48) against the longest shipped definition (1240 tokens), and `-max-arg-tokens` (6) against the longest observed argument (18 tokens). Raising a default in response is a **separate decision this skill does not make on its own** — start from the defaults (flag list above) and change one only when a run reveals a concrete problem.

Exit codes: `0` success; `1` reconstruction validation failed; `2` the run could not start (bad flag, corpus load, today's-catalog capture, or output write).

**On validation failure the tool still writes both the manifest and the report.** The report lists every failing metric and its reason, the stderr line reads `macroopt: VALIDATION FAILED — N metric(s) do not reconstruct; the proposal is not valid`, and the exit code is 1. An invalid manifest therefore lands on disk: treat it as the record of a failed run, never as an integration input. Stop and investigate; do not integrate an invalid result.

Read the complete output:

- Proposed macro definitions, and parameterized definitions with their argument mappings.
- Proposed metric expressions and macro occurrence information.
- Candidate scoring statistics and the headline comparison against today's catalog.
- Residual repeated fragments and why they were left unabstracted.
- The reconstruction validation result.

If the report shows `NOTE: a search bound stopped the loop before the corpus was exhausted`, the run hit a search cap (defaults: 200 macros, 100 iterations) and its proposal is truncated rather than exhaustive. Note it; do not tune parameters reflexively.

The optimizer is responsible for discovering the structure. Do not independently recreate its candidate discovery or substitute your own macro dictionary.

The optimizer's proposed dictionary and metric expressions are the primary deliverable of this stage. Treat them as a concrete transformation to adopt when they win, not merely a collection of suggestions.

## 4. Interpret and name the proposed macros

**Naming is the point of this stage, not a cleanup step afterward.** Discovery assigns provisional identifiers in extraction order (`opt_001`, `opt_002`, …) — they encode nothing and must never reach the shipped catalog.

For each proposed macro:

1. Examine its complete definition.
2. Examine its occurrences across the metric corpus.
3. Understand the concept or operation it represents.
4. Understand the meaning of its parameters.
5. Assign a concise, descriptive name.

Prefer semantic names over names describing the textual construction of a fragment.

For example, a macro representing a match-scoped predicate should have a name reflecting that purpose, rather than something generic like `match_id_expression_1`.

Precedent: the first integration run (2026-12-10) adopted 49 of the proposed macros under semantic names and rewrote 237 of the 417 built-in statements, leaving no provisional identifier behind.

Do not invent semantic meaning that the occurrences do not support.

### Parameterized macros

Pay particular attention to parameterized macros.

Parameters may represent arbitrary contiguous SQL fragments, not merely identifiers or column names.

Verify:

- Every invocation supplies the correct argument.
- Independent parameter slots remain independent.
- Repeated parameter references preserve identity.
- Multi-token arguments are handled correctly.
- Nested macro references work as intended.
- Parameter substitution does not introduce ambiguity with the existing expansion syntax.

Do not simplify the optimizer's parameterization merely because it differs from existing macro conventions. Adapt the implementation as necessary to support the proposed abstractions.

### SQL reserved keywords

Remember the distinction:

- Macros may contain SQL reserved keywords freely.
- A macro must not consist exclusively of SQL reserved keywords.

Do not reject useful macros simply because they contain `SELECT`, `WHERE`, `JOIN`, `FILTER`, or other SQL syntax.

## 5. Adopt the optimized dictionary

This is the central purpose of the workflow.

**Decision rule: adopt only if the proposal beats today's catalog.** The number is the report's headline — `savings vs today's catalog` — computed by one accounting (`Measure`, `internal/macroopt/cost.go`) applied identically to both catalogs:

- **Positive savings** — the proposal is smaller than what ships. Adopt it, validation permitting.
- **Negative savings** — the raw proposal costs more than the catalog it would replace. Do not adopt it wholesale. Either reconcile — adopt each macro and each statement change that pays for itself against the catalog as it stands, documenting every deviation — or stop and report. (For context, not a permanent claim: on 2026-12-10 the raw proposal lost, −29.0% against that day's catalog. Re-read the number on every run; never assume either outcome.)
- The `Reference — fully expanded SQL (NOT a saving)` figure can never move — every metric must reconstruct byte for byte — so it is never evidence for or against adoption.

Never judge the result by the manifest's `stats.compressionRatio` or `stats.savingsBytes`: those compare the proposal's statements against fully expanded SQL, which is the reference, not what ships (§8).

The existing macro catalog is historical input, not an architectural constraint — but neither is the proposal entitled to win. What ships is the yardstick.

You are explicitly authorized to:

- Rename existing macros.
- Delete existing macros.
- Consolidate multiple macros into one.
- Split existing macros where the optimized representation warrants it.
- Replace literal macros with parameterized macros.
- Replace parameterized macros with literal macros when more economical.
- Change macro invocation syntax if necessary and supported by the implementation.
- Rewrite every affected built-in metric expression.
- Remove obsolete abstractions and definitions.
- Restructure the catalog to reflect the new optimized vocabulary.

Do not preserve existing definitions merely because they already exist.

Do not maintain aliases or compatibility shims for obsolete definitions.

Do not let historical naming, organization, or implementation decisions bias the result.

### Adoption principle

Aim to reproduce the optimizer's proposed dictionary and metric expressions as faithfully as practical — once the decision rule says adopt.

Your contribution is to supply meaningful names and translate provisional output into the application's actual macro representation.

It is not to independently redesign the dictionary.

Deviate from the optimizer's proposal only when there is a concrete reason, such as:

- The proposal does not beat today's catalog and the deviation is what makes it (adopt only the parts that pay for themselves, and say so).
- A limitation of the existing macro expansion implementation.
- An ambiguity or correctness problem in a proposed parameterization.
- A materially better representation that preserves the optimizer's intended abstraction.
- A significant maintainability concern.

Document meaningful deviations.

Do not introduce compatibility aliases, preserve unused historical macros, or otherwise compromise the optimized result for backward compatibility.

### Do not over-optimize the optimizer

The optimizer is deliberately heuristic. Do not turn this integration task into an investigation of whether its output is mathematically optimal.

If the proposal validates, beats today's catalog, and its abstractions are coherent, adopt it.

Use judgment for obvious problems, not theoretical perfection.

If a proposed abstraction is slightly less elegant than an alternative but still reasonable, prefer adopting the optimizer's result over introducing unnecessary deviations.

### Final catalog

The resulting catalog should have:

- Meaningful, consistent macro names — no provisional identifiers.
- The adopted literal and parameterized abstractions.
- No redundant historical definitions.
- No unnecessary aliases.
- A coherent organization consistent with the new vocabulary.

The number of macros should remain substantially aligned with what was adopted from the proposal. Do not proliferate additional macros during naming or integration.

## 6. Update the application

Once the final dictionary is established:

1. Replace the existing macro definitions in their actual source of truth.
2. Update all affected built-in metric expressions.
3. Remove obsolete definitions.
4. Update any implementation details necessary to support the optimized parameterized macros.
5. Update tests that encode obsolete macro names, definitions, or catalog organization.
6. Re-capture the catalog baseline deliberately (`-update`, §2) and explain its diff.

Do not introduce a second macro catalog, alternate expansion mechanism, or runtime optimizer.

Keep the changes focused on the existing production architecture.

### Pre-release compatibility policy

This is a pre-release application.

There is no requirement to preserve compatibility with:

- Previously saved user-created metric expressions.
- Existing plugin metric expressions.
- Historical macro identifiers.
- Historical macro invocation syntax.
- Existing tests that enforce obsolete macro organization.

These are explicitly permitted breaking changes.

Do not waste effort preserving compatibility with representations that we are intentionally replacing.

The scope of SQL equivalence validation is the complete set of built-in metrics captured in the baseline.

Do not modify the semantics of user-created or plugin metrics as part of this task.

## 7. Validate exact equivalence

This is the most important stage.

After integrating the new dictionary and updating the built-in metric expressions:

1. Re-run the optimizer with the same flags (§3) and require `Validation: PASS` with exit 0. The tool performs this validation itself: each proposed expression, expanded through the production implementation (`store.ExpandMetricMacros`), must equal that metric's original expansion as exact string equality, and any failure fails the run.
2. Diff the post-change manifest against the pre-change manifest you kept in §2. Every `metrics[].original` must be byte-identical — that field is the production expansion of each built-in, and proving it did not move is the whole point. Because discovery runs over expanded SQL and never reads the catalog, the only expected differences are the stored macro forms (`metrics[].seedExpr`, `corpus.seedExprBytes`) and the `representation` snapshot's today-column and savings figures. Any other difference is a surprise to explain, never to accept.
3. Run the relevant tests, including the deliberately re-captured catalog baseline.

The requirement is:

`post_expansion(metric) === baseline_expansion(metric)`

Do not normalize SQL before comparing.

Do not accept equivalent query results as sufficient.

Do not accept successful SQL execution as sufficient.

Whitespace, ordering, punctuation, operators, literals, and all other textual content must remain identical.

We are changing representation, not queries.

If any metric differs:

- Identify the exact difference.
- Determine whether the discrepancy comes from macro definitions, parameter substitution, invocation placement, or an accidental metric edit.
- Correct the problem.
- Rerun the full validation.

Do not declare completion while any built-in metric fails exact equivalence.

### Validation must cover the complete corpus

Do not validate only metrics that were modified.

Every built-in metric must be checked, including metrics whose expressions appear unchanged.

The final validation should be reproducible and preferably automated as a test or development command — the optimizer re-run and the catalog baseline test are exactly that.

## 8. Evaluate the result

Once validation succeeds, evaluate the actual integrated catalog, not just the optimizer's theoretical proposal.

Report:

- Number of built-in metrics processed.
- Original number of macros, final number of macros, macros introduced, historical macros removed.
- Number of parameterized macros.
- Number of built-in metric expressions rewritten.
- Representation cost of both catalogs and the savings against today's catalog — **the decision number**, and the same accounting the report's headline used.
- The run's effective configuration (the report's `Effective configuration` block) — the reproduction record; every figure above should be quotable together with the flags that produced it.
- Whether the catalog baseline was re-captured, and what its diff was.
- Any optimizer-proposed abstractions deliberately rejected.
- Any meaningful deviations from the proposed dictionary.
- Any residual repeated fragments worth considering later.

Do not report statement-level compression against fully expanded SQL as an improvement: that figure (the manifest's `stats.compressionRatio` and `stats.savingsBytes`) measures the proposal against the reference, which cannot move, and says nothing about what ships.

Distinguish between the optimizer's proposal and the actual integrated result.

If the final catalog differs substantially from the proposal, explain why.

## 9. Completion criteria

The task is complete only when:

- The optimizer has run successfully (exit 0, `Validation: PASS`).
- The decision against today's catalog was made from the report's headline and recorded in the summary.
- Meaningful macro names have been assigned; no provisional identifier remains.
- The optimized vocabulary has been adopted — wholesale or reconciled, with deviations documented.
- Historical, obsolete definitions have been removed.
- Built-in metric expressions have been updated.
- Parameterized macros work correctly.
- Every built-in metric passes exact expanded-SQL equivalence validation (§7).
- The catalog baseline was re-captured deliberately and its diff explained.
- Relevant tests pass.

Finish with a concise summary of the changes, validation results, savings against today's catalog, and any outstanding opportunities or limitations.

Land the result: being asked to run this skill as part of an integration counts as the request. Commit the verified change on the branch you were asked to work on — the catalog integration, the updated tests and the deliberately re-captured baseline, with that summary as the message — and nothing else. Do not push, open pull requests, or sweep unrelated changes into the commit. If you were not asked to land it, leave the tree uncommitted and report its exact state instead.

## 10. Temporary development workflow

This optimizer and its accompanying agent skill are temporary development tools.

They are intended to be used repeatedly as the built-in metric catalog evolves, up until Spectra's first official release.

Do not introduce permanent runtime dependencies or product-facing functionality for them.

The optimizer should remain easy to rerun, and the skill should remain capable of repeating the complete rebuild workflow against the latest built-in metric corpus.

Once the initial release is ready, this development tooling can be retired.

---

## Working principles

**Adopt when it wins.** The proposal is the target when it beats today's catalog; the historical catalog has no entitlement to survive, but neither is a proposal that costs more than what ships entitled to replace it.

**Correctness over savings.** Never sacrifice exact SQL equivalence to make the dictionary smaller.

**Meaning over mechanical naming.** A provisional identifier is never an acceptable name in the shipped catalog. Macros should communicate reusable SQL concepts.

**Algorithmic discovery, semantic integration.** Trust the optimizer to find structural opportunities; use judgment to give them human meaning.

**Breaking changes are acceptable.** This is pre-release software. Do not introduce compatibility shims for historical representations.

**Evidence over assumptions.** Inspect actual definitions, expansion behavior, and occurrences before changing anything, and read the savings number on every run instead of assuming the proposal wins or loses.

**Finish the rebuild.** Do not stop after generating a report or making incremental improvements. The deliverable is the integrated, adopted macro dictionary and its updated built-in metrics, with exact equivalence proven.
