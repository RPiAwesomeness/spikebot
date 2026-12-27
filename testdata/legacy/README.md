# Legacy import fixtures

Use one scenario directory at a time as the legacy data root. Each contains guild directories in the same layout as the contents of `persistentData`. All IDs and names are synthetic.

| Scenario | Guild ID | Signatures required | Players | Guests included | Playing | Signed, undated |
| --- | --- | --- | ---: | ---: | ---: | ---: |
| valid | 900000000000000001 | Yes | 6 | 1 | 4 | 4 |
| valid | 900000000000000002 | No | 2 | 1 | 0 | 0 |

Preserve the exact IDs, names, skills and signed flags. User `800000000000000001` appears in both guilds with different data. Keep the two records independent. Guest IDs include the `g` prefix. Skill -1 means undefined.

Require an explicit target session for the first guild's four playing IDs. Flag all four signed records for review, including the inactive player. Reimport into the same session and check that totals stay at eight players and four playing memberships.

Run each error case against an empty database. Preview should report the error before any writes.

- `orphan` includes playing ID `800000000000000008` without a player record.
- `malformed` uses a string for the integer skill field.
