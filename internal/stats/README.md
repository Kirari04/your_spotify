# Analytics integration

## Selecting rows

- Use the selected owner's visible listens for overall analytics. The SQLite predicate is
  `removed = FALSE AND artist_blacklisted = FALSE`. Item details and their comparison
  population include artist-blacklisted listens and still exclude removed listens.
  Duplicate detection uses the full history.
- Legacy period stats use `played_at_ms > start_ms AND played_at_ms < end_ms`.
  Discovery needs the visible history strictly before the end, including any listen
  at or before the start. Use the same selection for every aggregate in one response.
  When combining multiple SQLite queries, use one read snapshot so visibility and
  canonical track updates cannot split the aggregates.
- Group tracks by canonical track ID and use the listen's recorded album, primary
  artist, timestamp, and duration. Join catalog fields after selecting or grouping
  unless a calculation requires them. Use a single row per listen, including when
  filtering by featured artists. Map a missing ID to the empty string for `Listen`.
  The legacy overview and discovery counts include a missing-ID bucket. Discovery
  and collaborative ranking can include that bucket in the limit before catalog
  enrichment. Artist-share rankings exclude it and still include its plays in step
  totals.
- Resolve a non-nil IANA location from the user setting, then the instance setting
  and the legacy fallback `Europe/Paris`. The runtime needs system timezone data
  or Go's embedded `time/tzdata`. Default the first weekday to Monday and use
  `min(end, now)` as the overview's as-of instant.

## Streaming and pre-aggregation

`SummarizeListeningSeq`, `DiscoveriesSeq`, and `LongestSessionsSeq` can consume a
single pass over a SQLite cursor. Prefer a narrow projection over eager history
pages. The adapter owns the query context, row scanning, and cursor closure.
Check query, scan, and iteration errors before returning an aggregate. An
iterator ending on a scan error may have already produced a partial result.
When ranking with a nonpositive session limit, the iterator is skipped.

| Calculation | SQL and Go responsibilities |
| --- | --- |
| Overview | Stream filtered rows to Go for IANA wall-clock buckets, streaks, and clump. The clump input is the play count of each local date and hour. Merge both occurrences of an hour during a fall-back transition before squaring its count. A fixed UTC offset or UTC-hour pre-grouping loses information for some timezones. If distinct identity tracking dominates, calculate its counts in SQL or use narrow numeric keys internally. SQLite `COUNT(DISTINCT id)` drops NULL, so include a missing-ID group where the legacy metric does. Benchmark a separate distinct query against the streamed pass before adopting it. |
| Discoveries | Prefer pre-grouping in SQL when the full visible history is large. Count tracks whose earliest visible timestamp falls in the open interval. For each artist, pair the earliest visible timestamp before the end with the lowest canonical Spotify track ID at that timestamp, and count only plays within the period. Rank eligible artists by period plays descending and binary Spotify artist ID ascending. Select the first-track ID from the minimum timestamp's rows, since separate minima could name a track played later. Apply the limit before catalog enrichment. |
| Sessions | Stream ordered timestamps and listen records into the bounded Go ranking. Use `ORDER BY played_at_ms ASC, id ASC` for repeatable order at a shared timestamp. Split on a gap strictly greater than the threshold after the immediately preceding listen's end, including overlaps. Measure from the first start to the last row's end. Keep chronological input order for equal elapsed lengths. For unusually large sessions, consider computing ordered session boundaries from timestamp and duration columns using SQL window functions and loading details for the winners in the same snapshot. |
| Artist shares, taste, and collaborative rankings | Pass grouped counts to Go. Artist-share totals include uncredited listens. Taste groups retain canonical track, recorded album, and local play year. Collaborative results use per-user item plays and each selected user's total plays from the same visible period, including users with zero plays. Preserve Spotify IDs for ranking ties. Artist shares use legacy alphanumeric `localeCompare` order, and collaborative uses binary ID order. |

## Reproducing parity and benchmarks

Run from the repository root with Node 24, Corepack, and Go. The Vitest checker
compares the shared JSON fixture with the actual legacy TypeScript exports for
sessions, local dates, period dates, streaks, weekly grouping, artist ranking,
and musical age. The Go test checks the same expected values.

```bash
corepack pnpm --filter @your_spotify/server... install --frozen-lockfile
LC_ALL=en_US.UTF-8 corepack pnpm --dir apps/server exec vitest run --root ../.. \
  --config apps/server/vitest.config.mts --globals internal/stats/testdata/legacy-parity.test.mjs
go test ./internal/stats -run '^TestLegacyParity$'
go test -race ./internal/stats
go vet ./internal/stats
go test ./internal/stats -run '^$' -bench '^BenchmarkHistory' -benchtime=3x -count=3
```

The slice benchmarks exclude input construction. The stream benchmarks generate
650,000 rows on demand using prebuilt strings. Both exclude database scanning,
row decoding, and catalog enrichment.
