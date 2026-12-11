# controller

API и жизненный цикл запусков; владелец Tamerlan.

Реализовано (Go, 14 ноября 2026): HTTP API (`/api/scenarios`, `/api/runs`, события, cancel, reduce, export), состояние запуска VALIDATING→RESETTING→READY→RUNNING→ASSERTING→COMPLETED с CANCELLED/INFRA_ERROR, Postgres metadata store (`internal/controller/store`), идемпотентность по `(scenario_id, idempotency_key)`, 409 при занятом стенде. Проверено end-to-end на реальном docker-compose стенде: сценарий `config/scenario.example.json` воспроизводит двойной платёж, `POST /reduce` подтверждает минимальный набор вмешательств. Интеграционные тесты: `tests/integration/integration_test.go` (`go test -tags=integration ./tests/integration/...`).

Обновление 18 ноября 2026 (DEMO-52, подробности и результаты: VERIFICATION.md):

- Классификация исхода (`classify` в `orchestrator.go`), приоритет: TIMEOUT > INAPPLICABLE > ORIGINAL_FAILURE > OTHER_FAILURE > PASS. TIMEOUT — checkout не уложился в 15 с (контекст принадлежит контроллеру; orders передаёт контекст запроса, поэтому прерванный checkout не продолжает повторы), даже если дублирующий платёж успел пройти. INAPPLICABLE — любое активное вмешательство сработало не ровно 1 раз (счётчики возвращает proxy в ответе `DELETE /admin/runs/{id}/activate`, поле `fired`). ORIGINAL_FAILURE — только дубль платежа; отсутствие платежа — OTHER_FAILURE. Ошибка Reset или ошибка oracle — INFRA_ERROR, а не вердикт.
- `POST /api/runs/{id}/reduce` (синхронный): алгоритмы `ddmin`, `sequential`, `dependency_aware`, по умолчанию `ddmin`; неизвестный алгоритм — 422 `UNKNOWN_ALGORITHM`; занятый стенд — 409. Ответ: `reduction_id, run_id, state, accepted_intervention_ids, confirmed, one_minimal, unstable, runs_used, max_runs, max_seconds, confirmation_runs, cache_hits, skipped_invalid, stop_reason, error?, duration_ms`. Бюджет сценария ограничивается 100 запусками / 10 минутами. Повторное сокращение того же run допустимо (ID кандидатов `<run>-<reduction>-c<N>`).
- `GET /api/reductions/{id}` — сохранённая запись сокращения (таблица `reductions`; создаётся в `deploy/sql/metadata_schema.sql` и идемпотентно в `store.EnsureSchema` при старте). Неизвестный ID — 404 `REDUCTION_NOT_FOUND`.
- `POST /api/runs/{id}/cancel`: если run или его сокращение выполняется — `{"status":"cancel_requested"}`; run получает CANCELLED (не PASS), сокращение завершается со `stop_reason` `CANCELLED` и последним подтверждённым набором, родительский run не меняется. Если run уже завершён — 200 `{"status":"not_running","state":...}`, результат не переписывается.

Покрытие: пакетные тесты контроллера (`orchestrator_test.go`, 23 теста, in-memory фейки хранилища/runner/oracle/proxy/SUT) и интеграционные `tests/integration/acceptance_test.go`. TIMEOUT проверен только юнит-тестами, на живом стенде не вызывался (демо-клиент orders обрывает вызов через 3 с → 502 → OTHER_FAILURE). *С 8 декабря 2026 (DEMO-63) TIMEOUT вызывается вживую: `tests/integration/timeout_test.go`, подробности — VERIFICATION.md, раздел DEMO-63.*

Не реализовано/не проверено: полный шестисценарный сравнительный эксперимент из tests/EVALUATION.md; одновременно выполняется один запуск (один процесс); колонка `runs.runs_consumed` не используется (бюджет хранится в записи `reductions`).

Контракт: docs/07-architecture.md. Приёмка: docs/06-requirements.md. UX-прототип находится отдельно в prototype/.

Персистентность кандидатов (18 ноября 2026): в `candidates` одна строка на каждое выполнение (экранирующее и подтверждающие). Строка экранирующего запуска кандидата, воспроизведшего исходный сбой, хранит вердикт редуктора: `accepted=true` и `confirmations=3`, если кандидат подтверждён 3/3; если он нестабилен или остановка (бюджет, отмена, infra) наступила посреди подтверждения — `accepted=false` и `confirmations` = число подтверждающих прогонов, воспроизведших сбой (0–2). Подтверждающие строки и строки, не воспроизведшие сбой, остаются `false`/0, поэтому `WHERE accepted` даёт ровно принятые кандидаты, а `SUM(confirmations)` равно `confirmation_runs` у принятых. Вердикты записываются в конце сокращения (при отмене — тоже); при аварийном завершении процесса посреди сокращения они не записываются.

Обновление 3 декабря 2026 (подробности: VERIFICATION.md):

- **FR07, фиксация окружения.** При `POST /api/scenarios` окружение сценария привязывается к стенду (`environment.go`):
  - `seed_hash` = `TO_BE_COMPUTED` или пустой → хеш seed-файла стенда;
  - `checkout_timeout_ms` 0 → 15000;
  - пустой `image_digests` → ID образов стенда, если они известны.
  - Явные значения, отличные от стенда, дают **409 `ENVIRONMENT_MISMATCH`** со списком `mismatches: [{field, pinned, actual}]`. Новая версия под этот стенд создаётся явно: `POST /api/scenarios?repin=true`.
  - `POST /api/runs` и `POST /api/runs/{id}/reduce` для версии, окружение которой больше не совпадает со стендом, отвечают тем же 409 до занятия стенда.
  - Описание стенда берётся из `STAND_PROFILE` и `STAND_IMAGE_DIGESTS`. Вторую заполняет `scripts/stand-up.sh`; без неё digest-ы не сравниваются, и контроллер пишет об этом в лог при старте.
- **NFR01.** Список эндпоинтов задан одной таблицей `apiRoutes`. `TestAPIRoutes_ExactAllowList` фиксирует, что эндпоинтов для compose, SQL или shell нет.
- Ответ `POST /api/scenarios` содержит `environment`: окружение, к которому привязана версия. UI показывает и экспортирует именно его, а не заглушку из файла.

Обновление 7 декабря 2026 (DEMO-74, FR02/FR09: изоляция между запусками и безопасное завершение; результаты: VERIFICATION.md):

- **Конец запуска до вердикта.** После checkout контроллер: (1) `Settle` в proxy — закрыть приём и ждать запросы run в полёте, окно = `checkout_timeout` (15 с); (2) `Deactivate` — завершить область run в proxy и получить `fired`/`blocked` и счётчики; (3) `Seal` ограды test-app БД. Только после этого — ASSERTING и oracle. Запросы, не завершившиеся за окно, поздние (`late_rejected`) или с неизвестным исходом (`ambiguous`) → **INFRA_ERROR** с причиной `settlement incomplete …`, `… arrived after …` или `… without a known outcome`; вердикт (PASS и др.) в этом случае не выносится.
- **Отмена и TIMEOUT.** Settle пропускается: область run сразу завершается в proxy (задержанные и удерживаемые запросы не пересылаются), затем `Seal`. Очистка выполняется в контексте, не зависящем от отменённого (`context.WithoutCancel`), и ограничена 10 с на шаг; стенд освобождается только после неё. Отменённый run — CANCELLED, как и раньше.
- **Восстановление стенда.** Если конец предыдущего run не удался (ошибка settle/deactivate/seal, ошибка или неоднозначный ответ `Activate`, ошибка Reset) и при первом run после старта, следующий run перед Reset выполняет `AbortActive` в proxy (должно остаться 0 запросов в полёте) и `SealAll`. Не удалось — run получает INFRA_ERROR «stand recovery failed, run not admitted» и не допускается к стенду.
- **Старт контроллера.** После `EnsureSchema` — миграция ограды (`EnsureFence`) и `SealAll`, затем `MarkInterrupted`: runs в незавершённых состояниях получают INFRA_ERROR («controller restarted while the run was in progress; its outcome is unknown»), выполнявшиеся сокращения — новое состояние **`INTERRUPTED`** со `stop_reason` `INFRA_ERROR`. История не удаляется.
- **События.** `POST /api/runs/{id}/events` записывает событие, только пока run не в конечном состоянии (проверка в той же транзакции, `FOR SHARE`): событие завершённого run — **409 `RUN_FINALIZED`**, неизвестного — 404, `run_id` тела, не совпадающий с путём, — 400. Повтор того же `event_id` по-прежнему идемпотентен.
- **Тесты.** `lifecycle_test.go` (13): порядок settle → deactivate → seal → oracle, окно settle; незавершённый, поздний, неоднозначный конец → INFRA_ERROR без вызова oracle; отмена во время checkout и во время settle; TIMEOUT; ранняя ошибка после Reset; восстановление только при необходимости и блокировка допуска при неудачном восстановлении (запросы в полёте, ошибка SealAll); неудачный Activate помечает стенд; стенд удерживается до конца очистки; очистка с живым контекстом. `store/store_db_test.go` (2, нужен `REPRO_TEST_PG_DSN`): события только для незавершённого run, `MarkInterrupted` закрывает только незавершённое.

## Invariant catalog

- `ORACLE_CATALOG` points to the operator's invariant catalog; unset means the demo catalog (`payment_exactly_once`). An invalid catalog stops the controller at start. Format and guarantees: `internal/oracle/README.md`.
- `POST /api/scenarios` refuses an `invariant_id` the catalog does not register with `422 UNKNOWN_INVARIANT`, before anything is stored (`invariant_import_test.go`).
- ORIGINAL_FAILURE versus OTHER_FAILURE now follows the invariant's `original_failure` direction from the catalog; for `payment_exactly_once` it is unchanged (a duplicate charge is the original failure, no charge is a different one).

## Workload profile (DEMO-77)

- The run's business operation is no longer the hardcoded `POST {ORDERS_URL}/checkout`. `WORKLOAD_PROFILE` points to a JSON file with one HTTP request: `method`, absolute http(s) `url`, optional `headers`, optional JSON `body`, optional `failure_status` (lowest status that counts as a failed operation, default 500). Unset means the demo checkout on `ORDERS_URL`, byte-for-byte the request sent before; `config/workload-profile.example.json` spells it out. An unreadable or invalid profile stops the controller at start.
- Placeholders: `{{run_id}}` (the run id: the correlation key the oracle queries and the value the run fence admits, so the system under test must write it into the rows of the run) and `{{logical_operation}}` (first intervention's logical operation, or the scenario id). They are replaced in the URL (path-escaped), header values and every string of the body; the body is re-encoded, so a run id cannot break the JSON. Any other `{{...}}` is rejected at load.
- Validation: upper-case method, absolute http(s) URL, valid header names, one-line header values, valid JSON body, `failure_status` 200-599, unknown fields rejected. The profile is operator configuration, like the invariant catalog and the reset profile; scenarios and the API cannot change it (ADR-004).
- Classification is unchanged: a transport error or a status at or above `failure_status` is a failed operation (OTHER_FAILURE unless the invariant is violated); a call that outlives the checkout window is TIMEOUT.
- Tests: `workload_test.go` (default request equals the old demo request, a second profile with another method, path and header placeholders and a nested body, failure status, bodyless request, deadline reported as a timeout, rejected documents, the shipped example).
- Limits: one request per run; no response checks beyond the status; the profile is not part of the pinned FR07 environment.

## Package layout and gRPC control plane (10 December 2026)

Design: [docs/17-architecture-v2.md](../../docs/17-architecture-v2.md) (ADR-006, ADR-007).

- The controller is now `internal/controller` (a library: `Config`, `LoadConfig`, `Run`) plus
  `cmd/controller`. Runner, oracle and reducer stay in-process behind the orchestrator's
  interfaces (ADR-006).
- The public REST API is specified in `api/openapi/controller.v1.yaml`; `openapi_test.go`
  fails if the route table and the specification list different operations.
- `POST /internal/runs/{run_id}/events` is removed from the public port. The proxy records
  events through `EventIngestService` on `EVENTS_ADDR` (default `:7001`), which is not
  published to the host (NFR01). Refusals: `RUN_FINALIZED` (FAILED_PRECONDITION),
  `RUN_NOT_FOUND` (NOT_FOUND), `INVALID_EVENT` (INVALID_ARGUMENT).
- The proxy is driven through `ProxyControlService` (`PROXY_CONTROL_ADDR`, e.g. `proxy:9001`);
  the client sets a deadline of wait + 3 s on every call. The proxy interface of the
  orchestrator now takes a context; ending a run uses a context detached from the run's
  cancellation, as before.
- Operations: JSON logs (`log/slog`, `LOG_LEVEL`), graceful shutdown of both servers on
  SIGINT/SIGTERM, configuration validated at start (`config.go`).
