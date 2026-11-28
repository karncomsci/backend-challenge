# Lottery Search System: Design Proposal

This is the design for part two of the [challenge](CHALLENGE.md). As the challenge asks, it is a proposal only; no code in this repository implements it. The SQL below illustrates the design.

## Summary

- **Storage**: PostgreSQL holds every ticket and is the single source of truth.
- **Matching**: a pattern is turned into the list of numbers it matches. This is cheap because a 6-digit number has only 1,000,000 possible values, however many tickets exist.
- **Allocation**: one SQL statement finds available tickets for those numbers and reserves them, using `FOR UPDATE SKIP LOCKED`. Two users can never receive the same ticket, and neither waits for the other.
- **Speed-up**: each application instance keeps a 125 KB bitmap recording which numbers still have stock, so it never asks the database about sold-out numbers.

## Requirements and assumptions

From the challenge:

1. 10 million tickets, each a 6-digit number.
2. Search by a 6-character pattern of digits and `*` wildcards.
3. The same pattern must not return the same ticket to several users at the same time.
4. Search must perform well at 10M+ records.

Assumptions I made where the challenge is silent:

- **Numbers repeat.** There are 10 million tickets but only 1 million possible numbers, so on average 10 tickets share each number. Each ticket is a separate sellable item with its own ID. This matches real lotteries, which print each number in several sets.
- **A search reserves what it returns.** A search returns up to `n` tickets (for example 20) and holds them for that user for a short time (for example 5 minutes). The user buys some or none; unbought tickets return to the pool. "At the same time" means "while another user's reservation is active".
- **The guarantee is stronger than required.** The challenge asks that the *same pattern* never returns the same ticket twice. Different patterns can match the same ticket (`1****5` and `1*****`), so the design guarantees that no ticket is held by two users, whatever patterns they used.
- **One draw.** Supporting several draws means adding a `draw_id` column in front of every key.

Terms used below: a **number** is the 6-digit value; a **ticket** is one sellable item carrying a number; a **reservation** is a time-limited hold of a ticket for one user.

## Architecture

```mermaid
sequenceDiagram
    participant U as User
    participant A as Search service (stateless, N instances)
    participant B as Stock bitmap (in memory, per instance)
    participant D as PostgreSQL (primary)

    U->>A: search("1****5", n=20)
    A->>A: enumerate numbers matching the pattern, from a random start
    A->>B: keep numbers that still have stock
    A->>D: reserve up to n available tickets for these numbers (one statement)
    D-->>A: reserved tickets
    A->>B: clear the bit of any number that returned nothing
    A-->>U: tickets, reserved until T
    U->>A: purchase(ticket IDs) before T
    A->>D: mark sold, only if still reserved by this user
```

A background job returns expired reservations to the pool.

## Data model

```sql
CREATE TABLE tickets (
    id             bigint      PRIMARY KEY,
    number         integer     NOT NULL CHECK (number BETWEEN 0 AND 999999),
    status         smallint    NOT NULL DEFAULT 0,  -- 0 available, 1 reserved, 2 sold
    reserved_by    bigint,
    reserved_until timestamptz
);

-- Finds available tickets by number. Sold and reserved tickets are not in it,
-- so it shrinks as the draw sells out.
CREATE INDEX tickets_available ON tickets (number) WHERE status = 0;

-- Lets the expiry job find overdue reservations without scanning the table.
CREATE INDEX tickets_reserved ON tickets (reserved_until) WHERE status = 1;
```

The number is stored as an integer (`000123` is `123`) and formatted with leading zeros at the API boundary. An integer key keeps the index small.

## Wildcard matching

### The key observation

Matching 10 million rows against a pattern such as `**12**` is the hard way to look at the problem. A B-tree index cannot serve a pattern with a leading wildcard, so `number LIKE '__12__'` reads every row.

The pattern does not need to be matched against tickets at all. It can be matched against the **number space**, which has exactly 1,000,000 values and is known in advance. A pattern with `k` fixed digits matches exactly `10^(6-k)` numbers, and those numbers can be computed without touching the database:

| Fixed digits `k` | Example | Numbers matched | Tickets matched (average) |
| --- | --- | --- | --- |
| 6 | `123456` | 1 | 10 |
| 5 | `12345*` | 10 | 100 |
| 4 | `1234**` | 100 | 1,000 |
| 3 | `123***` | 1,000 | 10,000 |
| 2 | `****23`, `1****5` | 10,000 | 100,000 |
| 1 | `*****7` | 100,000 | 1,000,000 |
| 0 | `******` | 1,000,000 | 10,000,000 |

Position of the wildcards does not matter. `123***`, `***123`, and `1*2*3*` each match 1,000 numbers and cost the same. This is the main advantage over index-based approaches, which favour prefixes.

### Algorithm

1. **Parse** the pattern into fixed positions and free positions. Reject anything that is not 6 characters of digits and `*`.
2. **Enumerate** the matching numbers. With `f = 6 - k` free positions, count `i` from 0 to `10^f - 1` and write the digits of `i` into the free positions. Start from a random `i` and wrap around.
3. **Filter by stock.** Skip numbers whose bit in the stock bitmap is 0 (see below).
4. **Take a batch** of up to 1,000 candidate numbers and send them to the reservation statement.
5. If the statement returns fewer than `n` tickets and candidates remain, repeat from step 4 with the next batch.

Because each number has about 10 tickets, a request for 20 tickets is normally satisfied by the first two or three candidate numbers. The database stops scanning as soon as it has `n` rows.

The random starting point matters for two reasons. Users searching the same pattern are spread over different numbers, so they rarely touch the same rows. And tickets sell evenly across the matching numbers instead of always draining the lowest numbers first.

### Stock bitmap

Without help, a nearly sold-out pattern is the worst case: the service would probe many numbers that have no tickets left.

Each service instance therefore keeps one bit per number: 1 if the number probably has an available ticket. One million bits is 125 KB.

- **Built at startup** from `SELECT DISTINCT number FROM tickets WHERE status = 0`, an index-only scan of the partial index.
- **Cleared lazily.** When the reservation statement returns nothing for a number, that number's bit is cleared.
- **Refreshed periodically** (for example every 30 seconds) to pick up tickets returned by expired reservations.

The bitmap is only a hint. A stale 1 costs one wasted index probe. A stale 0 hides a ticket until the next refresh. Neither can cause a duplicate, because the database alone decides who gets a ticket. If the bitmap is lost, the instance rebuilds it.

It also answers "sold out" for a pattern without any database call.

## Allocation without duplicates

One statement both selects and reserves:

```sql
UPDATE tickets t
SET    status = 1,
       reserved_by = $user_id,
       reserved_until = now() + interval '5 minutes'
FROM (
    SELECT id
    FROM   tickets
    WHERE  number = ANY($candidate_numbers)
      AND  status = 0
    LIMIT  $n
    FOR UPDATE SKIP LOCKED
) picked
WHERE  t.id = picked.id
RETURNING t.id, t.number, t.reserved_until;
```

Why this is correct:

- `FOR UPDATE` takes a row lock on each ticket it selects. Only one transaction can hold the lock on a given ticket.
- `SKIP LOCKED` makes a second transaction pass over tickets that are locked, instead of waiting for them. It moves on to the next available ticket.
- Once the first transaction commits, the ticket has `status = 1`. It no longer satisfies `status = 0` and has left the partial index, so no later search can select it.

Two users running the same pattern at the same instant therefore get disjoint sets of tickets, and neither blocks the other. This is the same technique used to build job queues on PostgreSQL.

### Reservation lifecycle

```
available ──search──▶ reserved ──purchase──▶ sold
    ▲                    │
    └──── expiry ────────┘
```

- **Purchase** is conditional, so an expired reservation cannot be bought:

  ```sql
  UPDATE tickets SET status = 2
  WHERE  id = ANY($ticket_ids) AND status = 1
    AND  reserved_by = $user_id AND reserved_until > now();
  ```

  The service compares the number of rows updated with the number requested and fails the purchase if they differ.

- **Expiry** runs every few seconds:

  ```sql
  UPDATE tickets SET status = 0, reserved_by = NULL, reserved_until = NULL
  WHERE  status = 1 AND reserved_until < now();
  ```

  Purchase and expiry both check the row's current state under a row lock, so whichever commits first wins and the other changes nothing.

- **Abuse limit.** A user could otherwise reserve the whole draw. The service caps `n` per search and the number of active reservations per user.

- **Crashes.** If a service instance dies after reserving but before replying, the tickets simply expire and return to the pool. Nothing needs cleanup.

## Why PostgreSQL

| Need | How PostgreSQL meets it |
| --- | --- |
| No duplicate allocation | Row locks and `SKIP LOCKED` give exact, atomic allocation inside the database. No distributed lock is needed. |
| Durable sales | A sold ticket is money. ACID transactions and synchronous replication mean a committed sale survives a failover. |
| Query performance | The partial index is a few hundred megabytes and stays in memory. A search is a handful of index probes. |
| Operational simplicity | One well-understood system holds both the data and the concurrency control. Backups, monitoring, and failover are standard. |

Ten million small rows is a modest dataset for PostgreSQL: roughly 1 GB of table and indexes, which fits in memory on an ordinary instance.

### Alternatives considered

- **`LIKE` or regular expressions on the ticket table.** Simple, but any pattern with a leading wildcard scans all 10 million rows.
- **One column per digit, with composite indexes.** Works, but covering every combination of fixed positions needs 20 composite indexes. Each one slows down every write. Enumerating numbers needs one index.
- **Trigram index (`pg_trgm`).** Built for substring search. It does not help with patterns such as `1****5`, where the fixed characters are isolated.
- **Redis as the primary store.** A set of ticket IDs per number, with `SPOP` to take one atomically, is very fast. I rejected it as the source of truth because inventory and sales would then live in a store with weaker durability, and a second database would still be needed for the sales record, with reconciliation between the two. Redis remains a good option as a cache in front of PostgreSQL if one primary ever becomes the bottleneck.
- **Elasticsearch.** Handles wildcard queries well but has no transactional update. Two users would receive the same ticket.
- **A lock per pattern.** Serialising users of the same pattern satisfies the literal requirement, but different patterns overlap, so tickets would still need their own protection. It would also make users of a popular pattern wait in line.

## Performance analysis

Let `k` be the number of fixed digits and `n` the number of tickets requested.

| Step | Cost |
| --- | --- |
| Parse the pattern | O(1) |
| Enumerate and filter candidates | O(candidates examined). At most 10^(6-k) bit tests in the worst case; a few while stock is plentiful. |
| Find tickets | One index probe per candidate number until `n` rows are found. O(log N) each on the partial index. |
| Reserve tickets | `n` row updates and `n` index removals, in one round trip. |

- **Typical case** (stock available): about `n / 10` index probes and `n` row updates. This should take low single-digit milliseconds inside the database.
- **Worst case with the bitmap**: a full pass over 1,000,000 bits for `******` when almost everything is sold. Scanning 125 KB of memory takes well under a millisecond.
- **Worst case without the bitmap**: up to 10^(6-k) / 1,000 statements for an almost sold-out pattern. This is the case the bitmap exists to remove.
- **Hot patterns.** Many users on one pattern contend only for the rows they actually lock. The random start keeps them apart, and `SKIP LOCKED` removes waiting for the rest.

These are estimates from the shape of the queries, not measurements. Before production I would load 10 million tickets and measure the latency and throughput of the reservation statement under concurrent load, including the sold-out tail.

### Trade-offs

- Every reservation is a write on the primary, so search throughput is bounded by write throughput. Read replicas do not help allocation. This is the price of exact allocation.
- Updating `status` changes an indexed row, which creates dead index entries. Autovacuum must be tuned for this table.
- The bitmap can briefly hide a ticket that has just been returned by an expired reservation. The refresh interval bounds the delay.
- A retried search may reserve a second set of tickets. The first set expires on its own.

## Scaling further

1. **Scale up first.** The dataset fits in memory, so a larger primary goes a long way.
2. **Partition by number range** if one table becomes a write bottleneck. Because candidates are already lists of numbers, routing a batch to the right partition is direct.
3. **Partition by draw** when several draws run at once, and drop a draw's partition when it closes.
4. **Move hot allocation to Redis** as a last step: a set of available ticket IDs per number, with PostgreSQL still recording every reservation and sale. This adds a consistency problem between two stores and is only worth it if measurement shows the primary cannot keep up.
