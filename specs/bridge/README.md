# Restarting the event bridge, revision 1

Status: [approved](https://github.com/abakuc/latinum/pull/136#issuecomment-8264396496)
by the owner on 31 December 2026 for
[#132](https://github.com/abakuc/latinum/issues/132). Synthetic data only.

## The rule

**The bridge starts from a position Latinum has read and checked. If it dies,
Latinum starts it again a limited number of times, then stops.** No event is
skipped, and a payment whose event has not arrived is never reported as settled.

## Problem

The bridge is the TigerBeetle program that copies committed transfers to the
broker. It keeps its position as one message in a broker queue.

- **It can crash at every start.** When the stored timestamp ends in a zero
  byte, about 1 in 256, TigerBeetle 0.16.46 to 0.18.2
  [panics](https://github.com/tigerbeetle/tigerbeetle/issues/3991). The message
  stays, so starting again does not help. A
  [fix](https://github.com/tigerbeetle/tigerbeetle/pull/3990) is proposed
  upstream and not released.
- **The sandbox host stops with it.** `cmd/sandbox` exits when the bridge exits, for any
  reason. A person must start the installation again, and with this bug it dies
  again.

The ledger host, `cmd/ledger`, runs no bridge and is not affected.

## Starting

1. Read the message in `tigerbeetle.internal.progress.<cluster>` without
   acknowledging it, then return it to the queue.
2. Check it, then start the bridge with `--timestamp-last` set to exactly that
   timestamp.

| What the queue holds | Action |
| --- | --- |
| One valid message | Start with its timestamp |
| No queue, or no message | Start without the option. The bridge begins at the first event |
| A timestamp that is missing, zero, negative or out of the engine's range | Do not start. Stay unavailable |
| A release newer than the installed one | Do not start. The option skips TigerBeetle's own check, so Latinum must make it |
| More than one message, a body, or a failed read | Do not start |

The option is always passed, not only for a zero byte. That gives one path to
test, and the affected code is never reached. The value is never adjusted,
guessed or taken from the clock or the control store.

This skips nothing, because the bridge stores its position only after the
broker has confirmed the events before it. Some events may arrive twice. The
projection already accepts an identical event again without a second effect, and
quarantines one that differs.

## When the bridge dies

1. Log the exit and wait 1 second. Double the wait each time, up to 16 seconds.
2. Read the position again and start.
3. After five restarts in a row, the next death exits with an error, as today.
   A bridge that has run for 60 seconds starts the count again.

Meanwhile the host keeps running. A transfer without its event stays
unconfirmed and its scope has no new snapshot, which is how a late event is
handled today. Nothing is sent to the engine a second time because the bridge
died.

A failure of the broker, the consumer or the dead-letter route still stops the
host at once. An intended shutdown never restarts the bridge.

`cmd/demo` also starts from the checked position but does not restart the
bridge. Its fault tests stop programs on purpose and must see them stop.
The frozen M3 subjects keep their code, so their runs can still meet the bug.

## Tests

| Case | Must hold |
| --- | --- |
| All 256 low bytes of the timestamp, with the released 0.18.2 | The bridge starts every time |
| Bridge killed before, during and after a batch of events | Every transfer has one receipt and nothing is missing |
| Bridge killed six times quickly | The host exits with an error |
| Each bad message in the first table | The bridge does not start and no snapshot appears |
| Transfer made while the bridge is down | Unconfirmed until its event arrives, then settled once |
| Shutdown while waiting to restart | The host exits cleanly and starts nothing |

Planted faults, each of which must fail a test: add one to the timestamp, take
the current time as the position, ignore a newer release, acknowledge the
message while reading it, and restart without a limit.

The [finite model](bridge.allium) covers one start: the bridge runs only from
a checked and exact position. It says nothing about timing, the broker or
TigerBeetle. It needs registration and the protected proof gate before the
change is called proven.

Container tests run on CI.

## Choices for the owner

1. **Restart, up to five times.** The alternative is to stop at the first
   death, as today, and only fix the start. That is simpler, but one brief
   fault then stops every scope in the installation.
2. **Keep passing the position after TigerBeetle releases a fix.** The
   alternative is to remove it then. Keeping it means one tested path.

## What it will not do

- Repair a damaged position message. A person decides that.
- Cover several bridges, a broker cluster or a production deployment.
- Upgrade TigerBeetle. That is a separate change when a fixed release exists.
