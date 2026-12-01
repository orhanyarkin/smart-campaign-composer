# Runbook

The long form of the README's [Runbook](../README.md#runbook) section. The commands run
from the repository's root. The ports are those of the README's [Run](../README.md#run)
section ([WALKTHROUGH.md](WALKTHROUGH.md#ports-and-metrics)).

| Situation | Look | Do |
|---|---|---|
| A service is not healthy after `docker compose up` | `docker compose ps`, then `docker compose logs <service>` | Fix what the log says and run `docker compose up` again; every service waits for the ones it needs |
| The status page (http://localhost:8080/durum) shows a red row | `make status` prints the same check as JSON | The row names the part: the database, the migrations, the seed or the worker; `docker compose logs <service>` says why |
| The dashboard says "Durdu" (the worker's heartbeat is older than 15 s) | `docker compose ps worker`, `docker compose logs --tail 50 worker` | `docker compose restart worker`. Leases run out after 30 s and the deliveries are claimed again; the idempotency keys keep anything from going out twice |
| The dashboard says "Bekliyor", with retries | `docker compose logs --tail 50 mock-provider`, and the worker's `scc_provider_requests_total` at http://127.0.0.1:8082/metrics | The provider is failing or slow; the worker keeps retrying for up to 5 attempts per message |
| The dashboard says "Sırada" | The count of messages ahead | Nothing: other campaigns' messages go first |
| A second worker was started (`docker compose run worker`, or on another host) | Its own log says "another worker holds the send lock; standing by": `docker compose ps -a` names it (`scc-worker-run-…`), and `docker logs <name>` shows the log; `docker compose logs worker` shows only the first | Nothing: it takes over when the first stops |
| "Teknik bir sorun oluştu." (`llm_rejected`) | `docker compose logs --tail 50 api` | The key, the model or a setting in `.env` is wrong; fix it and run `docker compose up -d api`, which starts the api again with it |
| "Yapay zekâ hizmetine ulaşılamadı" (`llm_unavailable`) | `make status` shows which LLM is active, and `docker compose logs --tail 50 api` the failed calls | Try again later: the Claude API was unreachable, overloaded or rate-limited after the SDK's own retries |
| `make trivy` (or `make security`) fails on a HIGH in the web or db image whose fixed version it names | The image's `apk upgrade` layer came from Docker's build cache, made before the fixed package was out; CI builds without that cache. Seen in this repo on 2026-12-01: Trivy named OpenSSL 3.5.9-r2 as the fix, and a build without the cache installed it | `docker compose build --no-cache web db`, then run the scan again |
| Start again with fresh data | | `docker compose down -v`, then `docker compose up`; this deletes the local database |
