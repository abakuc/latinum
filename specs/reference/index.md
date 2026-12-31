# Reference index

All 16 reference pages and 19 language-independent coding pages in the navigation reviewed on 18 December 2026. The [source baseline](https://github.com/tigerbeetle/tigerbeetle/tree/45b27bacd72db46881371549109d09e43a7057f1/docs) matches the 0.18.2 test client. That review read 0.18.1. The [differences to 0.18.2](https://github.com/tigerbeetle/tigerbeetle/compare/0.18.1...0.18.2) were read on 31 December 2026. They change formatting in four pages and no rule. Each row identifies a related projection and its selected obligation. A link alone makes no claim of complete formalisation. Client tutorials, operations and the distributed consensus implementation are outside this index.

| Official page | Model | Selected obligation |
|---|---|---|
| [coding](https://docs.tigerbeetle.com/coding/) | [sessions](sessions.allium) | How to combine the contracts |
| [coding/api-changes](https://docs.tigerbeetle.com/coding/api-changes/) | [sessions](sessions.allium) | Pin result and zero-amount semantics to the client version |
| [coding/data-modeling](https://docs.tigerbeetle.com/coding/data-modeling/) | [account-flags](account-flags.allium) | Integer units, codes and metadata |
| [coding/financial-accounting](https://docs.tigerbeetle.com/coding/financial-accounting/) | [split](split.allium) | Conserve each asset separately |
| [coding/linked-events](https://docs.tigerbeetle.com/coding/linked-events/) | [chains](chains.allium) | Close each chain and isolate neighbouring chains |
| [coding/recipes](https://docs.tigerbeetle.com/coding/recipes/) | [exchange](exchange.allium) | Recipe index and composition |
| [coding/recipes/balance-bounds](https://docs.tigerbeetle.com/coding/recipes/balance-bounds/) | [capacity](capacity.allium) | Guard the bound with a control account |
| [coding/recipes/balance-conditional-transfers](https://docs.tigerbeetle.com/coding/recipes/balance-conditional-transfers/) | [capacity](capacity.allium) | Temporarily move and restore a threshold |
| [coding/recipes/balance-invariant-transfers](https://docs.tigerbeetle.com/coding/recipes/balance-invariant-transfers/) | [capacity](capacity.allium) | Cap the actual amount by available funds |
| [coding/recipes/close-account](https://docs.tigerbeetle.com/coding/recipes/close-account/) | [closing](closing.allium) | Select one or both sides and void to reopen |
| [coding/recipes/correcting-transfers](https://docs.tigerbeetle.com/coding/recipes/correcting-transfers/) | [returns](returns.allium) | New opposite transfer, partial and full return |
| [coding/recipes/currency-exchange](https://docs.tigerbeetle.com/coding/recipes/currency-exchange/) | [exchange](exchange.allium) | Ledger-local legs plus a fee under one quote |
| [coding/recipes/multi-debit-credit-transfers](https://docs.tigerbeetle.com/coding/recipes/multi-debit-credit-transfers/) | [split](split.allium) | All debit and credit legs commit together |
| [coding/recipes/rate-limiting](https://docs.tigerbeetle.com/coding/recipes/rate-limiting/) | [limits](limits.allium) | Reserve capacity until authoritative release |
| [coding/reliable-transaction-submission](https://docs.tigerbeetle.com/coding/reliable-transaction-submission/) | [sessions](sessions.allium) | Reuse original identity after an ambiguous reply |
| [coding/requests](https://docs.tigerbeetle.com/coding/requests/) | [outcomes](outcomes.allium) | Ordered result vector, conflicts and retries |
| [coding/system-architecture](https://docs.tigerbeetle.com/coding/system-architecture/) | [sessions](sessions.allium) | Separate ledger facts from application intent |
| [coding/time](https://docs.tigerbeetle.com/coding/time/) | [time](time.allium) | Logical ordering and nanosecond expiry |
| [coding/two-phase-transfers](https://docs.tigerbeetle.com/coding/two-phase-transfers/) | [time](time.allium) | Pending, post, void, partial capture and expiry |
| [reference](https://docs.tigerbeetle.com/reference/) | [outcomes](outcomes.allium) | Request and data type inventory |
| [reference/account-balance](https://docs.tigerbeetle.com/reference/account-balance/) | [history](history.allium) | Post-event history and timestamps |
| [reference/account-filter](https://docs.tigerbeetle.com/reference/account-filter/) | [history](history.allium) | Direction, intersection, bounds and reverse order |
| [reference/account](https://docs.tigerbeetle.com/reference/account/) | [account-flags](account-flags.allium) | Lifecycle, limits, metadata and six flags |
| [reference/query-filter](https://docs.tigerbeetle.com/reference/query-filter/) | [queries](queries.allium) | Limits, metadata and cursor direction |
| [reference/requests](https://docs.tigerbeetle.com/reference/requests/) | [outcomes](outcomes.allium) | Eight request operations |
| [reference/requests/create_accounts](https://docs.tigerbeetle.com/reference/requests/create_accounts/) | [account-flags](account-flags.allium) | Account validation and per-row status |
| [reference/requests/create_transfers](https://docs.tigerbeetle.com/reference/requests/create_transfers/) | [modes](modes.allium) | Transfer validation and per-row status |
| [reference/requests/get_account_balances](https://docs.tigerbeetle.com/reference/requests/get_account_balances/) | [history](history.allium) | Historical balance requires retained history |
| [reference/requests/get_account_transfers](https://docs.tigerbeetle.com/reference/requests/get_account_transfers/) | [history](history.allium) | Match history by transfer timestamp |
| [reference/requests/lookup_accounts](https://docs.tigerbeetle.com/reference/requests/lookup_accounts/) | [lookup](lookup.allium) | Match by identity, omit missing IDs |
| [reference/requests/lookup_transfers](https://docs.tigerbeetle.com/reference/requests/lookup_transfers/) | [lookup](lookup.allium) | No fabricated transfer on a miss |
| [reference/requests/query_accounts](https://docs.tigerbeetle.com/reference/requests/query_accounts/) | [queries](queries.allium) | Filter by metadata and ledger |
| [reference/requests/query_transfers](https://docs.tigerbeetle.com/reference/requests/query_transfers/) | [queries](queries.allium) | Reverse pagination and intersection |
| [reference/sessions](https://docs.tigerbeetle.com/reference/sessions/) | [sessions](sessions.allium) | At most one outstanding request per session, recovery after uncertainty |
| [reference/transfer](https://docs.tigerbeetle.com/reference/transfer/) | [modes](modes.allium) | Nine flags, pending references and field compatibility |
