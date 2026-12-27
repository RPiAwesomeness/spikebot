# Local Turso schema

Run from the repository root with an explicit local file path.

```sh
go run ./cmd/schema -db ./spikebot.db
```

The helper creates missing objects in one transaction. Reruns preserve rows. It compares stored definitions with the bundled SQL after normalizing Turso’s whitespace. A mismatch rolls back the transaction and exits nonzero. The schema helper initializes the database. The bot still uses JSON.

Enable `PRAGMA foreign_keys = ON` on every writing connection before beginning a transaction. Verify that `PRAGMA foreign_keys` returns 1. All timestamps use Unix seconds.

## Import one guild

Use a stable backup of the guild directory. Its name supplies the guild ID. The destination must be empty or an exact match for this import. A database containing another guild is rejected.

```sh
go run ./cmd/import \
  -source ./testdata/legacy/valid/900000000000000001 \
  -db ./spikebot.db \
  -event 700000000000000001
```

The importer defaults to `America/Chicago`. Use `-time-zone` to specify a different IANA time zone.

The example uses synthetic IDs. For a real import, verify the Discord event belongs to this guild. The importer creates the supplied session link locally.

Omit `-event` to import the roster, guild settings, and signatures without a session or attendance. The preview warns that the importer skips `playingList.json`, even when the file contains players.

Provide `settings.json` and `playerData.json`. With `-event`, also provide `playingList.json`. A top-level JSON `null` means empty data. Missing required files, duplicate keys, incomplete records, malformed values, and orphaned memberships stop the import before approval.

Use ↑ and ↓ to select a player, ← and → to change pages, and Enter to inspect the full row. An asterisk marks a clamped skill. After visiting all pages, press `a` to review the destination and insert count. Press `y` to commit, Escape to return, or `q` to cancel. The interface requires at least 40 columns and 14 rows. Redirecting input or output prints the full preview without writing.

The importer checks the source files and destination again after confirmation. A conflict or failed write rolls back the transaction. Compare the final counts with the preview and rerun the same command to verify an exact retry with zero inserts. Review every undated signature, including those of players outside the playing group.

## Legacy import mapping

- Create a guild settings row with a validated IANA time zone. Preserve `requireSignatures` in `require_signatures` for review, defaulting to false.
- Allocate a stable roster ID for each player. Preserve the full source key in `legacy_player_id` and reuse the matching roster ID on retries. Copy member IDs into `discord_user_id`. Leave this field null for guests and retain the entire `g`-prefixed role ID. Copy names verbatim.
- Translate skill `-1` to `NULL` before clamping numeric values to 0–99. Zero is a defined skill. For incremental updates, start an undefined skill at −1, add the adjustment, then clamp. An increase of one yields 0. Increasing 99 yields 99.
- Map `signed=false` to no waiver row and `signed=true` to a waiver at Unix 0. The `player_signatures` view returns null for never signed, 0 for an undated signature requiring review, or the latest positive timestamp. A dated renewal resolves the review requirement while retaining earlier records.
- When importing attendance, resolve every playing ID against the guild roster before writing. Report malformed records and orphan IDs before import.

## Eligibility and lifecycle

Use live Discord event times to determine the active session. Close check-in during overlaps. One attendance row represents presence. Checkout deletes that row and leaves the override in place. A new session starts empty.

Team selection requires an unarchived player with current attendance, a defined skill, and a current waiver or override for the active event. Guests also require `guest_confirmed_at`. A null Discord ID identifies a guest. Linking an account preserves the roster ID. Resolve duplicate Discord identities manually. Archive by setting `archived_at` and clearing attendance in one transaction. Retain waiver and override history.

Reject future signing times. Unix 0 never qualifies. Convert a positive timestamp to the guild’s local signing date. The waiver expires at the start of the local anniversary date 12 months later. An override expires at the event’s live end.

- A July 10, 2025 signature qualifies through July 9, 2026 and expires at local midnight on July 10.
- A February 29, 2024 signature expires at the start of February 28, 2025.
- In America/New_York, July 10, 2025 at 00:30 UTC falls on July 9 locally. The waiver expires at the start of July 9, 2026 local time.
