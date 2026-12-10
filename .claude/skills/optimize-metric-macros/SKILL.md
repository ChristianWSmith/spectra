---
name: optimize-metric-macros
description: Rebuild Spectra's built-in metric macro dictionary using the SQL macro optimizer. Runs the optimizer, interprets and names its proposed abstractions, adopts the optimized dictionary, rewrites built-in metrics, and validates exact expanded-SQL equivalence. Use when optimizing, rebuilding, or reorganizing the metric macro catalog.
---

# Optimize Spectra Metric Macros

## Objective

Rebuild Spectra's macro dictionary using the development-only SQL macro optimizer.

The existing macro catalog has evolved incrementally during development. Its organization reflects historical implementation decisions, not necessarily the best possible abstractions across the entire metric corpus.

The optimizer discovers a better representation algorithmically. Your job is to interpret its output, assign meaningful names, integrate the proposed dictionary, and validate the result.

**The objective is to adopt the optimizer's proposed macro vocabulary as the new canonical dictionary, within reason. This is a rebuild, not an incremental cleanup.**

Spectra is pre-release. There is no requirement to preserve compatibility with historical macro definitions, names, invocation syntax, or previously persisted metric expressions.

The one non-negotiable correctness requirement is:

**Every built-in metric must produce exactly the same fully expanded SQL before and after the transformation.**

## 1. Understand the implementation

Before making changes, inspect:

- The existing macro catalog and its source of truth.
- Built-in metric definitions and registration.
- The production macro expansion implementation.
- The optimizer implementation and invocation instructions.
- The optimizer's output format and manifest.
- Existing tests covering macros and metric rendering.

Understand the actual syntax and behavior of macro definitions, parameter declarations, invocations, and nested expansion.

The database schema provides useful context:

The `metrics` table contains:

- `expr`: the macro-bearing expression displayed by the editor.
- `run_expr`: the fully expanded SQL.
- `origin`: the metric origin, including the built-in distinction.

The schema documents that `ExpandMetricMacros` writes the expanded representation at save time.

Use the actual production metric definitions and rendering pipeline. Do not construct an independent approximation of the metric corpus.

Do not assume that the schema fully describes the macro implementation. The production code is authoritative.

## 2. Capture the baseline

Before modifying any source files:

1. Enumerate all built-in metrics.
2. Render each metric through the production macro expansion pipeline.
3. Capture its fully expanded SQL.
4. Associate each captured SQL string with a stable metric identifier.
5. Preserve this baseline throughout the workflow.

Use the optimizer's baseline functionality if it provides an appropriate mechanism. Otherwise, capture the baseline independently.

Do not rely exclusively on `metrics.run_expr` if it might be stale. Verify that the captured baseline represents the current built-in definitions expanded using the current production macro catalog.

The baseline is immutable for the duration of this operation.

## 3. Run the optimizer

Run the development-only optimizer using its documented invocation.

Start with its default configuration. Do not spend time experimenting with parameters unless the initial results reveal a concrete problem.

Read the complete output, including:

- Proposed macro definitions.
- Parameterized macro definitions and argument mappings.
- Proposed metric expressions.
- Macro occurrence information.
- Candidate scoring and compression statistics.
- Residual repeated fragments.
- Reconstruction validation results.

The optimizer is responsible for discovering the structure. Do not independently recreate its candidate discovery or substitute your own macro dictionary.

If the optimizer fails reconstruction validation, stop and investigate. Do not integrate an invalid result.

The optimizer's proposed dictionary and metric expressions are the primary deliverable of this stage. Treat them as a concrete transformation to adopt, not merely a collection of suggestions.

## 4. Interpret and name the proposed macros

The optimizer may produce provisional identifiers. Replace these with meaningful names consistent with Spectra's naming conventions.

For each proposed macro:

1. Examine its complete definition.
2. Examine its occurrences across the metric corpus.
3. Understand the concept or operation it represents.
4. Understand the meaning of its parameters.
5. Assign a concise, descriptive name.

Prefer semantic names over names describing the textual construction of a fragment.

For example, a macro representing a match-scoped predicate should have a name reflecting that purpose, rather than something generic like `match_id_expression_1`.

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

**Replace the historical macro vocabulary with the optimizer's proposed vocabulary as faithfully as practical.**

The existing macro catalog is historical input, not an architectural constraint.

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

Aim to reproduce the optimizer's proposed dictionary and metric expressions as faithfully as practical.

Your contribution is to supply meaningful names and translate provisional output into the application's actual macro representation.

It is not to independently redesign the dictionary.

Deviate from the optimizer's proposal only when there is a concrete reason, such as:

- A limitation of the existing macro expansion implementation.
- An ambiguity or correctness problem in a proposed parameterization.
- A materially better representation that preserves the optimizer's intended abstraction.
- A significant maintainability concern.

Document meaningful deviations.

Do not introduce compatibility aliases, preserve unused historical macros, or otherwise compromise the optimized result for backward compatibility.

### Do not over-optimize the optimizer

The optimizer is deliberately heuristic. Do not turn this integration task into an investigation of whether its output is mathematically optimal.

If the proposed representation is coherent, valid, and substantially achieves the intended compression, adopt it.

Use judgment for obvious problems, not theoretical perfection.

If a proposed abstraction is slightly less elegant than an alternative but still reasonable, prefer adopting the optimizer's result over introducing unnecessary deviations.

### Final catalog

The resulting catalog should have:

- Meaningful, consistent macro names.
- The optimized literal and parameterized abstractions.
- No redundant historical definitions.
- No unnecessary aliases.
- A coherent organization consistent with the new vocabulary.

The number of macros should remain substantially aligned with the optimizer's proposed dictionary. Do not proliferate additional macros during naming or integration.

## 6. Update the application

Once the final dictionary is established:

1. Replace the existing macro definitions in their actual source of truth.
2. Update all affected built-in metric expressions.
3. Remove obsolete definitions.
4. Update any implementation details necessary to support the optimized parameterized macros.
5. Update tests that encode obsolete macro names, definitions, or catalog organization.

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

1. Render every built-in metric using the production macro expansion implementation.
2. Compare its expanded SQL against the captured baseline.
3. Require exact string equality for every metric.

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

The final validation should be reproducible and preferably automated as a test or development command.

## 8. Evaluate the result

Once validation succeeds, evaluate the actual integrated catalog, not just the optimizer's theoretical proposal.

Report:

- Number of built-in metrics processed.
- Original number of macros.
- Final number of macros.
- Number of macros introduced.
- Number of historical macros removed.
- Number of parameterized macros.
- Number of built-in metric expressions updated.
- Original and final total representation size, if measurable.
- Compression ratio and absolute savings.
- Any optimizer-proposed abstractions deliberately rejected.
- Any meaningful deviations from the proposed dictionary.
- Any residual repeated fragments worth considering later.

Distinguish between the optimizer's proposal and the actual integrated result.

If the final catalog differs substantially from the proposal, explain why.

## 9. Completion criteria

The task is complete only when:

- The optimizer has run successfully.
- Its proposed dictionary has been reviewed.
- Meaningful macro names have been assigned.
- The optimized vocabulary has been adopted.
- Historical, obsolete definitions have been removed.
- Built-in metric expressions have been updated.
- Parameterized macros work correctly.
- Every built-in metric passes exact expanded-SQL equivalence validation.
- Relevant tests pass.

Finish with a concise summary of the changes, validation results, compression improvements, and any outstanding opportunities or limitations.

Do not commit changes unless explicitly requested.

## 10. Temporary development workflow

This optimizer and its accompanying agent skill are temporary development tools.

They are intended to be used repeatedly as the built-in metric catalog evolves, up until Spectra's first official release.

Do not introduce permanent runtime dependencies or product-facing functionality for them.

The optimizer should remain easy to rerun, and the skill should remain capable of repeating the complete rebuild workflow against the latest built-in metric corpus.

Once the initial release is ready, this development tooling can be retired.

---

## Working principles

**Adopt, don't incrementally preserve.** The optimizer's proposed dictionary is the target. The historical catalog has no entitlement to survive.

**Correctness over compression.** Never sacrifice exact SQL equivalence to improve the dictionary.

**Meaning over mechanical naming.** Macros should communicate reusable SQL concepts.

**Algorithmic discovery, semantic integration.** Trust the optimizer to find structural opportunities; use judgment to give them human meaning.

**Breaking changes are acceptable.** This is pre-release software. Do not introduce compatibility shims for historical representations.

**Evidence over assumptions.** Inspect actual definitions, expansion behavior, and occurrences before changing anything.

**Finish the rebuild.** Do not stop after generating a report or making incremental improvements. The deliverable is the integrated, optimized macro dictionary and its updated built-in metrics, with exact equivalence proven.
