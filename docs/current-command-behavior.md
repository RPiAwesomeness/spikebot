# Current slash-command behavior

This is a snapshot of the Gateway bot, not a specification for the migration in [PLAN](../PLAN.md). **Source-inspected** means inferred from the current implementation; **test-verified** means covered by the named offline tests, not verified against live Discord. Tests cited below are in `internal/commands/*test.go` unless identified as responder tests.

## Scope and access

Source-inspected: commands are registered for configured guilds. An interaction in a channel outside the configured channel ID set is silently ignored; allowed-channel commands use the interaction's guild state. There is no organizer-role check in the handler. Responses are ordinary channel interaction responses, not intentionally ephemeral. `/help` prints a static command list that omits `/redo` and `/continue`. Test-verified: `TestCommandHarnessDispatch` exercises dispatch and channel behavior; the harness sends an ordinary caller without roles.

The offline command harness uses an in-memory HTTP transport, rejects unexpected outbound requests, and runs serially with temporary data directories without changing the working directory. It does not prove Gateway delivery, real Discord permissions, timing, or production behavior. Baseline build, test and vet passed as supplied; no final coverage figures are claimed.

## Inventory and options

The following are registered schema options, not guarantees that malformed interactions are safely validated. A member is a Discord user selection; a guest is selected by Discord role. Bulk selections have required `name_1` and optional `name_2` through `name_24`. Skill is an integer 0–99; adjustment `amount` is an integer 1–99.

| Command | Options and current behavior |
| --- | --- |
| `/help`, `/continue` | No options. Static help; continue a buffered response, respectively. |
| `/skill set`, `/skill increase`, `/skill decrease` | Required member `name` and `skill` or `amount`. Set or adjust skill; adjustments clamp to 0–99. |
| `/skill show`, `/skill show_all` | `show` requires member `name`; `show_all` has no options and lists tracked players by descending skill. |
| `/skill guest set`, `increase`, `decrease`, `show` | Same operations with required role `name`; mutations also require `skill` or `amount`. Unknown guest role reports `Role selected does not represent a guest`. |
| `/playing add`, `remove`; `/playing guest add`, `remove` | Bulk member or guest role selections. Add/remove IDs from the playing set and report names and, when nonzero, group size. Repeated adds/removes do not duplicate membership. |
| `/playing clear`, `show_all` | No options. Clear only playing membership, not players; show by descending skill or report `The playing group is empty`. |
| `/sign`, `/unsign` | Bulk member selections; set signed flag and report selected names. Repeating sets the same state. |
| `/require_signatures` | Required boolean `require`; changes whether team validation requires signatures. Default is false. |
| `/guest create` | Required string `name`, integer `skill`; optional boolean `signed` defaults false. Creates a guest role and record and adds the guest to playing. Exact existing player-name collision is rejected. |
| `/guest delete` | Required role `name`; removes guest from playing and records, then requests role deletion. |
| `/guest rename` | Required role `old_name` and string `new_name`; edits role then record. Rename does not check for duplicate names. |
| `/guest sign`, `unsign` | Bulk role selections; sets signed flags for recognized guests, reporting invalid roles separately. |
| `/guest show_all` | No options; list guests by descending skill. |
| `/teams` | Required integer `count` (schema minimum 2); optional integer `max_skill_gap`. Generate teams from current playing group. |
| `/redo` | No options; rerun with the last `/teams` options for this guild and the current playing group. |
| `/update_names` | No options; refresh tracked member names and remove unfetched non-guests from both records and playing. |

Test-verified scenarios: `TestMemberCommandLifecycle`, `TestMemberBulkMaximumAndUndefinedAdjustments`, `TestGuestsIntegrationLifecycle`, `TestGuestsIntegrationInvalidAndCollisions`, and `TestPersistentDefaults`. A new member's skill is `-1` (undefined) and signed is false; even adjusting undefined skill clamps it to zero. Skill and signature changes are not event-specific. Set and sign are repeatable state assignments; increase/decrease apply again on each invocation. Guest creation is not a repeatable no-op: the name collision is rejected. Guest deletion repeated with the old role reports an invalid guest.

## Verification matrix

`TestCommandSchemaContract` in [schema_test.go](../internal/commands/schema_test.go) checks the registered paths and option contract for **all** rows, including the help omissions and the schema/runtime default mismatch. The flow column identifies offline test coverage; it is not a claim that every possible failure or combination was exercised.

| Command paths | Test-verified flow and failures | Remaining limits |
| --- | --- | --- |
| `/help`, `/continue` | `TestCommandHarnessDispatch` in [integration_test.go](../internal/commands/integration_test.go); `TestCommandContinuationWorkflow` in [teams_integration_test.go](../internal/commands/teams_integration_test.go); responder split, isolation and send-failure tests in [responder_test.go](../internal/responder/responder_test.go). | Real interaction delivery and timing are untested. |
| `/skill set`, `increase`, `decrease`, `show`, `show_all`; `/playing add`, `remove`, `clear`, `show_all`; `/sign`, `/unsign` | `TestMemberCommandLifecycle`, `TestMemberBulkMaximumAndUndefinedAdjustments`, `TestMemberLookupFailuresAndIncompleteListDefect`, `TestCommandStorageFailuresAndIgnoredNameSaveDefect` in [members_integration_test.go](../internal/commands/members_integration_test.go); deterministic save/corruption branches in `TestCommandFailureSettingsStorage`, `TestCommandFailurePlayingSave`, `TestCommandFailurePlayerSave`, `TestCommandFailureCorruptPlayers`, and `TestCommandFailureCorruptPlaying` in [failures_integration_test.go](../internal/commands/failures_integration_test.go). | Incomplete member list is simulated, not an actual >1000-member guild. |
| `/skill guest set`, `increase`, `decrease`, `show`; `/playing guest add`, `remove`; `/guest create`, `delete`, `rename`, `sign`, `unsign`, `show_all` | `TestGuestsIntegrationLifecycle`, `TestGuestsIntegrationInvalidAndCollisions`, `TestGuestsIntegrationHTTPFailures`, `TestGuestsIntegrationStorageFailures` in [guests_integration_test.go](../internal/commands/guests_integration_test.go); `TestCommandFailureGuestStorage` in [failures_integration_test.go](../internal/commands/failures_integration_test.go). | Simulated role and storage failures do not establish real Discord permission or role-hierarchy behavior; partial failures need reconciliation. |
| `/require_signatures`, `/teams`, `/redo` | `TestTeamsCommandEligibilityAndRedo`, `TestTeamsCommandGuildIsolationAndRestart`, `TestMalformedCommandKnownDefects` in [teams_integration_test.go](../internal/commands/teams_integration_test.go); `TestCreateTeamsInvariants` and `TestValidateTeamsEligibilityAndCount` in [teams_test.go](../internal/commands/teams_test.go). | Random search does not establish an optimum; malformed interactions are not generally validated. |
| `/update_names` | `TestMemberNamePrecedenceAndCurrentCacheDefect`, `TestUpdateNamesPreservesGuestsAndDeletesUnfetchedMembers` in [members_integration_test.go](../internal/commands/members_integration_test.go); `TestCommandFailureUpdateNamesPartialWrites` in [failures_integration_test.go](../internal/commands/failures_integration_test.go). | Unpaginated retrieval and deletion risk remain; no live large-guild test. |

Malformed option omissions and unknown subcommands are exercised by `TestMalformedCommandKnownDefects`, not asserted safe. The matrix does not cover live Discord Gateway timing, permissions, or production data.

## Teams and redo

Source-inspected and test-verified by `TestCreateTeamsInvariants`, `TestValidateTeamsEligibilityAndCount`, and `TestTeamsCommandEligibilityAndRedo`: every selected player must have defined skill and, when required, be signed; eligibility errors precede insufficient-player errors. There must be at least as many players as teams. With a valid team count and bounded skills (0–99), the randomized search distributes each player once, with team sizes differing by at most one. It compares team **average** skills and stops after finding a qualifying arrangement or the 100 ms search limit. Output says `Teams found:` or `No valid team. Best option:`; the latter is the best sampled arrangement, not proof that no valid arrangement exists or a guarantee of the exact optimum.

Known discrepancy, test-verified by `TestCommandSchemaContract` and `TestTeamsCommandEligibilityAndRedo`: the schema description says the default gap is 5, but implementation uses **1**. `/teams` saves options before validation, including for a failed invocation; `/redo` uses those guild-scoped in-memory options, errors `teams has not yet been called` before any call, and loses them on restart. It does not replay a previous roster or arrangement. Malformed interactions bypassing the schema are not safely handled: missing options for `skill`, `playing`, `guest`, or `teams` can panic. A zero team count does not panic: it produces `Teams found:` with no teams and omits even present players. `TestMalformedCommandKnownDefects` verifies these defects and that unknown `skill`, `playing`, and `guest` subcommands are silently ignored; these cases are distinct from valid schema behavior. `TestTeamsCommandGuildIsolationAndRestart` verifies isolated options and simulated restart reset.

## Names, JSON and partial failures

Source-inspected and test-verified by `TestMemberNamePrecedenceAndCurrentCacheDefect`, `TestMemberLookupFailuresAndIncompleteListDefect`, `TestUpdateNamesPreservesGuestsAndDeletesUnfetchedMembers`, `TestCommandStorageFailuresAndIgnoredNameSaveDefect`, `TestLoadUserNameShadowedFound`, `TestPersistentPartialWrites`, and `TestPersistentSaveFailureKeepsCachedMutation`, plus `TestCommandFailureSettingsStorage`, `TestCommandFailurePlayingSave`, `TestCommandFailurePlayerSave`, `TestCommandFailureUpdateNamesPartialWrites`, `TestCommandFailureCorruptPlayers`, `TestCommandFailureCorruptPlaying`, and `TestCommandFailureGuestStorage` in [failures_integration_test.go](../internal/commands/failures_integration_test.go):

- Member display names prefer server nickname, then global name, then username. The cached name lookup shadows its found flag, so it reports not found even for an existing record and fetches again; a single lookup does not refresh an existing stored name. Some name-save errors are ignored; mutations can remain in memory despite failed persistence.
- State is per-guild JSON for settings, player records, and playing IDs, loaded into memory and saved separately. Missing files initialize defaults; malformed JSON produces an error response. Separate writes are not a transaction, and a failed save may leave cached changes. A playing ID without a player record causes `playing userID not found in list of players` for roster and team reads.
- Bulk member lookup uses one member-list request with limit 1000, without pagination. An incomplete response can add an unresolved ID to playing, creating an orphan. `/update_names` treats unfetched non-guests as departed and deletes their records and playing membership, while preserving guests. The incomplete-list test demonstrates this risk with a simulated incomplete list; it does **not** demonstrate an actual runtime guild with more than 1000 members.
- Lookup and storage errors generally appear in the interaction response. Single lookup failures report `failed to get user info`; bulk request failures report `failed to get users' info`. Partial operations are not rolled back.

Guest lifecycle is also nontransactional. Test-verified by `TestGuestsIntegrationHTTPFailures` and `TestGuestsIntegrationStorageFailures`: create requests the role before saving the guest and then adding playing membership, so later failure can leave a role or record behind; rename edits the role before saving the name, so a storage failure can leave them inconsistent; delete removes local state before requesting role deletion, and ignores role-delete errors while reporting success. Retry after a partial failure is not guaranteed to repair the earlier step. `TestGuestsIntegrationInvalidAndCollisions` covers invalid selections and collisions.

## Long responses

Source-inspected and test-verified in `internal/responder/responder_test.go` by `TestResponseBoundaryAndSplitChoices`, `TestMultibyteSplitCorruptsUTF8AtJSONEncoding`, `TestMultiplePagesContinuityAndExhaustion`, `TestGuildIsolationAndSharedCallersAndChannels`, `TestLongResponseOverwritesAndShortResponseRetainsBuffer`, `TestInitialSendFailureDoesNotReplaceBuffer`, and `TestFailedContinuationLosesConsumedPage`:

- Messages over 2000 **bytes** are split with a `/continue` prompt, preferring a newline, then whitespace, in the final 100-byte search window; remainder is trimmed. Byte slicing can split UTF-8 and corrupt text when encoded as JSON.
- One in-memory buffer is shared per guild, across callers and channels, and isolated from other guilds. `TestCommandContinuationWorkflow` also verifies that another allowed channel can consume it through the command handler. A successful new long response overwrites the remainder; a short response leaves it untouched. Restart loses buffers.
- `/continue` consumes the buffered text before sending. Exhaustion reports `no response output to continue`; a failed continuation send loses the consumed page. A failed initial long send does not replace the prior buffer.

## Future, not current behavior

[PLAN](../PLAN.md) proposes organizer-role **and** allowed-channel enforcement, autocomplete backed by stable guest IDs instead of guest roles, scheduled events and check-in, waiver expiry and overrides, Turso persistence, and signed HTTP interactions. These are migration requirements, not current command guarantees. Offline fixtures do not verify real Gateway timing, role hierarchy or permissions, live Discord behavior, production data, or the planned migration. No coverage percentage is asserted.
