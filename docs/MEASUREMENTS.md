# Measurements

The long form of the README's [Measurements](../README.md#measurements) section. The
table of what the tests cover beyond the happy path is in the README
([Beyond the happy path](../README.md#beyond-the-happy-path)).

**Send rate** (FR-SND-02). With the mock's random failures off, 1,000 messages per
channel, both channels at once, on one worker:

| When | Messages a second, per channel | Rate-limit 429s from the mock |
|---|---|---|
| Slice 5, 2026-12-01 (pull request #9) | 97.8 to 98.5 | 0 |
| Slice 8, 2026-12-01, after the send lock, three runs | 97.5 to 97.8 | 0 |
| After B-1, 2026-12-02, whose claim also reads the approval's send time, three runs | 97.4 to 98.1 | 0 |

This is the one shared run, under the race detector, of
`TestSend_NoRateLimit429sAndAtLeast90PerSecondWithoutFailures`, which logs these
figures and asserts at least 90 a second and no 429, and of
`TestSend_DispatchLogAtMost100PerChannelInAnySlidingSecond`, which asserts that no
sliding second holds more than 100; the mock answers each call in 50 to 300 ms. The
limit, not the database, sets the speed. The slice 8 and B-1 runs were on an AMD Ryzen
5 7500F (8 threads) under WSL2 with Docker 29.9.3, each B-1 run a process of its own
(`go test -v -count=1`, since the test's run is shared within a process).

**Failures and recovery, by hand on the stack** (slice 5, pull request #9): a send of
2,502 messages with the worker killed in the middle and started again ended with every
accepted message delivered exactly once and none of the 28 failed ones delivered;
`docker compose stop worker` exits 0 after it logs "stopped". The sample campaign (246
SMS and 286 emails) with the default mock profile completed in about 10 s on an empty
queue. In slice 8, on a clean clone with no `.env`, the four sample campaigns that
`make e2e` sent one after another ended 7.7 to 10.2 s after their approval, each with
526 messages accepted and 6 failed, as the mock's default failures make them. There, a
second worker started with `docker compose run worker` stood by and took the lock when
the first was stopped; the first, started again, stood by in turn and took the lock
back once the second stopped.

**The eval** (D-09, `eval/results/ledger.md`): 26 runs, $8.90 computed from usage. The
Console bill matched the first six, the model choice, at $2.98. The five later runs of
the content call, for the copy rules ($2.20), and the 15 of the 5.6 comparison ($3.71)
are computed only.
