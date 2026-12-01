# Beyond the happy path, and the measurements

The long form of the README's [Beyond the happy path](../README.md#beyond-the-happy-path)
and [Measurements](../README.md#measurements) sections.

## Beyond the happy path
The e2e test drives the happy path in a browser, and again with the keyboard only. The
rest of the suite is mostly about what goes wrong. A selection, each row with a test
that fails when the behaviour breaks (every test names its requirement with
`Covers:`, and `make trace` checks that each requirement in SPEC has one):

| What goes wrong | What must hold | Test | SPEC |
|---|---|---|---|
| A model that a hostile brief took over answers with a wider audience, a consent field, SQL in a value, a phishing link, a changed discount or a huge list | Each answer is rejected before it reaches SQL, a template or the provider | `TestInjection_CompromisedModelOutputsAreRejected` | NFR-SEC-01 |
| A hostile value reaches the audience query | It is a bound parameter, never SQL; SQL handed to pgx is a constant everywhere | `TestAudienceQuery_HostileValueIsBoundNotExecuted`, `TestSQLGuard_PgxCallsUseConstantSQL` | FR-AUD-03, NFR-SEC-06 |
| The brief asks for something the rule cannot express (income, gender) | The flow stops at the audience, with the usable fields; no copy and no approval | `TestAudience_UnsupportedCriteriaBlocksContentAndApproval` | FR-AUD-05 |
| Claude answers with copy that breaks a rule, three times | Each problem goes back to it; after the third, nothing is saved | `TestGeneration_FailsAfterThreeInvalidAttemptsWithoutSaving` | FR-CNT-08 |
| An answer cut off at `max_tokens`, a refusal | The first counts as invalid; a refusal ends the stage with no retry | `TestGeneration_TreatsMaxTokensTruncationAsInvalid`, `TestGeneration_DoesNotRetryRefusalFromTheAPI` | FR-CNT-08 |
| Claude is down, slow, or rejects the request | A controlled error per case, within the 3-minute stage limit; a rejected request is not retried | `TestGeneration_LLMUnavailableReturnsControlledError`, `TestGeneration_StageTimeoutCapsTotalTimeAcrossAttempts`, `TestGeneration_RejectedRequestEndsWithLLMRejectedAndIsNotRetried` | NFR-REL-05, FR-LLM-03 |
| The stream breaks halfway, the page closes, a newer run starts | Half a message is never kept; the call is cancelled; the older run cannot overwrite the newer | `TestContentStream_UpstreamBreakEndsWithUnavailable`, `TestContentStream_ClientDisconnectCancelsLLMCall`, `TestGeneration_NewRequestCancelsPreviousAndDiscardsStaleResult` | FR-CNT-09, FR-CNT-12 |
| JSON split at any byte across stream chunks | The incremental parser reports what `encoding/json` decodes, and never panics | `FuzzIncrementalJSON_MatchesEncodingJSON` | FR-CNT-09 |
| An SMS that fits until `{{first_name}}` is the longest name | It is rejected on the rendered text, in runes | `TestSMS_RejectsBodyOver160RunesAfterRender` | FR-CNT-03 |
| The brief is edited while Claude works on it | The answer for the old brief is not saved over the new one | `TestAudience_BriefEditedDuringRunIsNotOverwritten` | FR-BRF-02 |
| Two tabs edit, or approve, the same copy | One edit wins and the other gets 409 with the current copy; 20 parallel approvals write one snapshot | `TestEditContent_ParallelEditsWithSameBaseHashOnlyOneWins`, `TestApprove_ParallelRequestsWriteSnapshotOnceAndReturnSameApproval`, `TestApprove_StaleHashReturns409WithCurrentContent` | FR-CNT-11, FR-APR-03, NFR-CON-02 |
| The audience grew, or a longer name joined it, between the count and "Onayla" | Nothing is approved or queued; the screen asks again or opens the edit | `TestApprove_LargerFrozenCountReturns409AndEnqueuesNothing`, `TestApprove_RevalidatesLimitsOnFrozenSnapshot` | FR-APR-05, FR-CNT-03 |
| Someone changes an approved campaign behind the API | The database refuses it | `TestApprove_DatabaseRefusesChangesToAnApprovedCampaign` | FR-APR-01 |
| Consent is withdrawn after approval, or during the send | That person's remaining messages are skipped, checked again at every attempt | `TestSend_ConsentRevokedBetweenRetriesIsSkipped`, `TestSend_UnsubscribeDuringSendSkipsRemainingEmail` | FR-SND-04, FR-CNT-15 |
| The provider answers 5xx, 429, nothing at all, or takes the message and drops the answer; the worker is killed | Every delivery ends, none is delivered twice, the counts add up | `TestChaos_NoDuplicateAndAllTerminalUnderFailuresAndRestart` | NFR-REL-02 |
| The provider took the message on the last attempt, and the worker died before it recorded that | The next worker's confirming call gets the original result: accepted, delivered once | `TestSend_CrashAfterAcceptOnTheLastAttemptEndsAccepted` | FR-SND-08 |
| No answer even to the confirming call | The delivery ends "outcome unknown", never "failed" | `TestRetry_OutcomeStillUnknownAfterTheConfirmingCallEndsUnknown` | FR-SND-06 |
| A 429 from the provider | The whole channel waits for Retry-After; the other channel goes on | `TestSend_429PausesWholeChannelForRetryAfter`, `TestSend_429OnSMSDoesNotPauseEmail` | FR-SND-07 |
| 1,000 messages a channel at full speed | At most 100 in any sliding second, at least 90 a second, no 429 from the mock's own limit | `TestSend_DispatchLogAtMost100PerChannelInAnySlidingSecond`, `TestSend_NoRateLimit429sAndAtLeast90PerSecondWithoutFailures` | FR-SND-02 |
| A second worker on the same database, or a worker whose lock session ends | Only the lock holder sends | `TestSend_SecondWorkerSendsNothingWhileTheFirstHoldsTheLock`, `TestSend_WorkerThatLosesTheLockStopsSendingUntilItTakesItAgain` | FR-SND-02 |
| The database goes away, the provider never answers, the worker is stopped | The worker stops claiming and resumes; the call times out; a stop finishes the calls in flight | `TestWorker_ResumesAfterDatabaseOutage`, `TestProvider_CallToStalledServerTimesOut`, `TestWorker_GracefulShutdownFinishesInFlightAndStopsClaiming` | NFR-REL-05, NFR-REL-01, NFR-REL-03 |
| The worker stalls, or another campaign is ahead in the queue | The dashboard tells the two apart | `TestCampaignStats_MarksAStaleHeartbeat`, `TestCampaignStats_CountsOtherCampaignsMessagesAhead`, vitest `Dashboard shows a banner when the worker heartbeat is stale` | FR-OBS-01 |
| A link in a message is rewritten to point elsewhere; a mail scanner opens the unsubscribe link | The short link goes only to the stored target; opening the page unsubscribes no one | `TestShortLink_IgnoresTargetInQueryOrHeaders`, `TestUnsubscribe_GetShowsConfirmationWithoutRevoking` | NFR-SEC-05, FR-CNT-15 |
| Logs and errors along a whole campaign | No name, email or phone in any log; the API key never in a log or a response | `TestLogs_FullCampaignFlowLeaksNoPII`, `TestConfig_APIKeyNeverAppearsInLogsOrResponses` | NFR-SEC-03, NFR-SEC-04 |

## Measurements
**Send rate** (FR-SND-02). With the mock's random failures off, 1,000 messages per
channel, both channels at once, on one worker:

| When | Messages a second, per channel | Rate-limit 429s from the mock |
|---|---|---|
| Slice 5, 2026-12-01 (pull request #9) | 97.8 to 98.5 | 0 |
| Slice 8, 2026-12-01, after the send lock, three runs | 97.5 to 97.8 | 0 |

This is the one shared run, under the race detector, of
`TestSend_NoRateLimit429sAndAtLeast90PerSecondWithoutFailures`, which logs these
figures and asserts at least 90 a second and no 429, and of
`TestSend_DispatchLogAtMost100PerChannelInAnySlidingSecond`, which asserts that no
sliding second holds more than 100; the mock answers each call in 50 to 300 ms. The
limit, not the database, sets the speed. The slice 8 runs were on an AMD Ryzen 5 7500F
(8 threads) under WSL2 with Docker 29.9.3.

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

**The eval** (D-09, `eval/results/ledger.md`): 11 runs, $5.19 computed from usage. The
Console bill matched the first six, the model choice, at $2.98; the five later runs of
the content call, for the copy rules, are computed only.
