# Published configuration

`catalog_heads` holds optimistic-concurrency publication pointers. Each `catalog_versions` payload is immutable: save a new draft, validate on the server, then explicitly activate it with the head revision. Replacing a head retires the previous version; it stays readable for frozen historical interviews and submissions. Restoring an earlier validated version is an explicit activation, and resetting clears the head so new interviews use built-in v1 defaults. Every mutation writes a content-free audit entry in the same transaction.

Admin endpoints require `knowledge.read`, `catalog.write`, or `catalog.publish` as appropriate:

- `GET /api/v1/admin/catalog?kind=TEMPLATE|RUBRIC|PROBLEM` returns versions, heads, and built-in schema examples.
- `POST /api/v1/admin/catalog` saves `{kind,name,payload}` as a new immutable draft.
- `POST /api/v1/admin/catalog/{id}/validate` validates the stored draft.
- `POST /api/v1/admin/catalog/{id}/activate` takes `{expectedRevision}`.
- `POST /api/v1/admin/catalog/reset` takes `{kind,expectedRevision}`.

Template publication changes new interviews' foundation/experience targets and follow-up limit (0–2). The supported stage topology and main-question counts (3/5/8) remain fixed. Rubric publication copies exact rational stage weights and supported dimension weights into the new interview plan; the assessment engine actually computes from that frozen copy. Foundation/experience dimension names remain fixed and weights total 100 per stage. Coding's internal trusted-test 60 points plus reference-assessment 40 points remain fixed. Old plans without a rubric dimension map retain v1 constants.

Problem publication supports an immutable pool payload `{"problems":[...]}` (and reads the legacy single-problem payload for compatibility). Each entry exposes bounded `topics` and `difficulty` metadata, while its executable behavior is selected only from the server-side registered original protocol registry. Administrator JSON cannot provide drivers, tests, comparators, runtimes, or arbitrary executables. The v1 registry contains three independently implemented original protocols: `original-missing-integer/problem-v1`, `original-longest-consecutive/longest-consecutive-v1`, and `original-maximum-subarray/maximum-subarray-v1`. Each has fixed Go/JavaScript drivers, sample/formal tests, integer comparator, and resource profile. New coding interviews select deterministically by requested topic/difficulty and the owner's five most recent coding interviews: exact match first, then explicit topic/recent relaxation stages; the selected problem ID, catalog version, and `problemSelectionFallback` are frozen in the interview. `GET /problems/{id}?version=` resolves the frozen metadata and registered public statement/template without exposing hidden tests or editorial notes. Hot 100 or other third-party content is not bundled.

Actual MySQL tests cover publication preconditions, stale head conflicts, frozen plan lookup, reset behavior, and dispatch of a retired immutable problem snapshot. Pure scoring tests prove a changed published dimension map changes the actual total and survives mutation of the original configuration map. Judge tests use an explicit protocol double; they do not prove an external sandbox deployment.
