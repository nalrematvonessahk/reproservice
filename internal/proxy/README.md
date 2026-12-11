# proxy

HTTP interception и scheduler; владелец Tamerlan.

Реализовано (Go, 14 ноября 2026): маршрутизация `/{target}/...` между демо-сервисами orders/payments/inventory, сопоставление по Selector (logical_operation+source+target+method+normalized_path+attempt), действия `delay`, `http_error` (синтез до upstream) и `drop_response_after_success` (upstream завершается, событие логируется, затем соединение с вызывающим обрывается — реализовано через hijack соединения). Редактирование Authorization/Cookie/Set-Cookie перед логированием. Admin API (`/admin/runs/{run_id}/activate|deactivate`) ограничивает действие вмешательств текущим активным запуском. Проверено реальным прогоном: события `forwarded`→`dropped`(parent_event_id)→повторный `forwarded` видны в `GET /api/runs/{id}/events`.

Обновление 18 ноября 2026 (DEMO-52): `DELETE /admin/runs/{run_id}/activate` теперь отвечает `{"status":"deactivated","fired":{"<intervention_id>":<число срабатываний селектора>}}` — для каждого активированного вмешательства возвращается, сколько раз его селектор совпал за запуск (0, если не совпал). Контроллер трактует число, не равное 1, как INAPPLICABLE (FR03). Юнит-тесты: `internal/proxy/fired_test.go` (2); вживую проверено сценарием с селектором, который никогда не срабатывает (INAPPLICABLE вместо PASS). Прочее поведение proxy не менялось.

Контракт: docs/07-architecture.md. Приёмка: docs/06-requirements.md. UX-прототип находится отдельно в prototype/.

Обновление 3 декабря 2026 (подробности: VERIFICATION.md):

- **NFR02, исправлен дефект.** Прокси больше не подменяет `Authorization`/`Cookie` на `[redacted]` у запроса, который уходит в сервис: раньше это ломало собственную авторизацию сервисов. Секреты не попадают в журнал по построению: в `schema.Event` нет полей с заголовками, прокси не пишет заголовки в лог. Проверка — `TestProxy_SecretsForwardedIntactButNeverRecorded` (контрольный секрет доходит до upstream, но отсутствует в событиях и логе прокси).
- **FR04.** Задержка теперь отражается в журнале: событие ответа получает `action_id` вмешательства и `result: "faulted"`. Раньше оно записывалось как обычное `forwarded` без `action_id`.
- **Тесты обработчика** (`handler_test.go`, настоящий обработчик между фейковым upstream и фейковым контроллером):
  - `http_error` синтезируется без обращения к upstream;
  - задержка выдерживается и записывается;
  - `drop_response_after_success` даёт два события со связью `parent_event_id`;
  - ответ upstream не из диапазона 2xx передаётся без изменений.
- **NFR04.** Накладные расходы прокси измерены, см. `tests/overhead/README.md`.
- **FR13, порядок запросов.** Запрос вмешательства с `depends_on` удерживается, пока предшественники не выполнятся в этом запуске, но не дольше `DEPENDENCY_HOLD_MS` (по умолчанию 2000 мс). Не дождался — уходит без сбоя, событие `result: "held"`, а `DELETE .../activate` возвращает `blocked`; контроллер ставит INAPPLICABLE. Тесты: `dag_test.go`. Подробности: VERIFICATION.md.

Обновление 7 декабря 2026 (DEMO-74, FR02/FR09/FR13: жизненный цикл запроса запуска; результаты: VERIFICATION.md):

- **Область запуска.** Каждый активированный run получает свою область (контекст, счётчик запросов в полёте, признак приёма). Запрос run обслуживается в контексте области, а не вызывающего: отказ вызывающего (orders, таймаут клиента 3 с) запрос не отменяет, завершение run — отменяет. Тело запроса буферизуется (до 1 МиБ) до задержки, поэтому обрыв клиента не влияет на дальнейшую обработку.
- **Задержка (FR04) и удержание FR13** ждут таймер *или* конец run. Конец run во время ожидания → ответ 503 `RUN_ENDED`, запрос в upstream **не** отправляется, в лог proxy — строка `… not forwarded`. Раньше `time.Sleep` и удержание FR13 после окончания всё равно пересылали запрос — это и был дефект DEMO-64. Вызов upstream, уже начатый к моменту конца run, доводится до конца (ограничен `UPSTREAM_TIMEOUT_MS`, по умолчанию 10000 мс): его обрыв не отменил бы обработку в сервисе, а только сделал бы исход неизвестным. Вызов, прерванный этим таймаутом, считается *неоднозначным*.
- **Изменение семантики FR04 (осознанное).** Задержанный запрос, от которого вызывающий уже отказался, теперь после задержки доходит до upstream (как в реальной сети), если run ещё идёт. Пример: задержка `payments /charge` дольше 3 с → orders повторяет попытку, исходная попытка тоже списывает → двойной платёж, ORIGINAL_FAILURE. До DEMO-74 тот же сценарий давал PASS или OTHER_FAILURE. Поставляемые и debug-сценарии используют задержки 20–50 мс и не затронуты; результаты старых версий сценариев с задержкой дольше таймаута вызывающего с новыми не сравнимы.
- **Новый admin API.**
  - `POST /admin/runs/{run_id}/settle?timeout_ms=N` — закрыть приём запросов run и ждать (не дольше N мс и не дольше, чем ждёт вызывающий), пока ни один его запрос не в полёте. Ответ: `settled, pending, late_rejected, ambiguous`. Запрос run, пришедший после закрытия приёма, получает 503 `RUN_NOT_ADMITTING` и считается в `late_rejected`.
  - `DELETE /admin/runs/{run_id}/activate?wait_ms=N` — завершить run: отменить его область, запомнить ID в ограниченном (256) списке завершённых, ждать обработчики. В ответ к `fired` и `blocked` добавлены `settled, pending, late_rejected, aborted, ambiguous`. Запросы завершённого run получают 503 `RUN_ENDED`; трафик без run и неизвестных run проходит как раньше.
  - `POST /admin/abort-active?wait_ms=N` — восстановление: завершить любой активный run и ждать все обработчики; ответ `aborted_run, pending`.
  - Повторная активация активного run сохраняет его область и учёт запросов в полёте. Активация другого run при активном — 409, завершённого — отказ.
- **Таймауты сервера.** `ReadHeaderTimeout` 10 с и `ReadTimeout` 30 с, чтобы клиент, не дописавший тело, не удерживал счётчик запросов в полёте бесконечно. Таймаута записи нет: задержка законно держит ответ `delay_ms`.
- **FR13.** «Завершение запуска сразу отпускает удерживаемые запросы» больше не верно: удерживаемый запрос при завершении run получает 503 и в upstream не уходит. `TestProxy_FinishReleasesHeldRequest` (dag_test.go) изменён соответственно; прежнее ожидание 200 закрепляло дефект. Отпускание без сбоя по истечении `DEPENDENCY_HOLD_MS` (`blocked`, `held`) не менялось.
- **Тесты.** `lifecycle_test.go` (16): конец run во время задержки, удержания и пересылки; таймаут вызывающего не отменяет запрос, а settle его дожидается; поздние запросы и запросы завершённого run; завершение с превышением ожидания; зависший upstream; таймаут обычной пересылки и `drop_response_after_success` — неоднозначные; `abort-active`; гонка 20 раундов одновременных запросов и завершения; ограниченность списка завершённых; повторная активация; settle прекращается при уходе вызывающего; JSON-контракт admin API.

## Route profile (DEMO-78)

- The services the proxy stands in front of come from the stand's configuration only. `ROUTES_FILE` points to a JSON route profile, `{"routes":[{"target":"payments","upstream":"http://payments:8082"}, ...]}` (`config/routes.example.json` is the demo stand's routing); `ROUTES` keeps the compact form `target=url,...` used by `deploy/docker-compose.yml`. Exactly one must be set. The built-in `payments`/`inventory` default is gone: without routes the proxy exits with `no routes configured`.
- Validation (both forms): at least one route; targets match `^[a-z0-9][a-z0-9_-]{0,62}$` (one path segment, the selector's `target`); `admin` and `healthz` are reserved; no duplicates; upstreams are absolute http(s) URLs without query, fragment or credentials. An upstream may have a base path (`http://svc:8080/api`); a trailing slash is trimmed.
- **Defect fixed.** On the plain forwarding path (no fault applied) an upstream base path was joined twice (`/api/v2/api/v2/comment`): `httputil.NewSingleHostReverseProxy` already prepends it. The fault path (`drop_response_after_success`) was correct. The demo routes have no base path, so the demo stand never hit it. Regression: `TestProxy_SecondRouteProfile`, which failed before the fix.
- Tests: `routes_test.go` (no default, the demo stand's `ROUTES` unchanged, file profile, both forms refused together, missing file, rejected entries, the shipped example, a second route profile with another target and a base-path upstream through the real handler on both paths plus an unknown target).

## Package layout and gRPC control plane (10 December 2026)

Design: [docs/17-architecture-v2.md](../../docs/17-architecture-v2.md) (ADR-006, ADR-007).

- The proxy is now `internal/proxy` (a library) plus `cmd/proxy` (the binary). The former 930-line
  `main.go` is split by responsibility: `scope.go` (run scope and lifecycle, unchanged logic),
  `handler.go` (data plane), `control.go` (control plane), `sink.go` (journal events), `proxy.go`
  (`Config`, `LoadConfig`, `Run`), `routes.go`.
- **The JSON admin API is gone.** `POST/DELETE /admin/runs/{id}/activate`, `POST .../settle` and
  `POST /admin/abort-active` are replaced by `reproservice.control.v1.ProxyControlService`
  (`Activate`, `Settle`, `Finish`, `AbortActive`, and `DescribeRoutes`, which lists the targets and their protocols for the controller's import-time check) on `CONTROL_ADDR` (default `:9001`). Semantics,
  bounds (waits ≤ 60 s) and counts are unchanged; refusals carry a `google.rpc.ErrorInfo` reason:
  `STAND_BUSY`, `RUN_ENDED`, `NOT_ACTIVE_RUN` (FAILED_PRECONDITION), `INVALID_WAIT`,
  `INVALID_RUN_ID`, `INVALID_INTERVENTION` (INVALID_ARGUMENT). Interventions received over the
  wire are validated again (`control.InterventionsFromPB`).
- **Events** go to the controller's `EventIngestService` (`CONTROLLER_EVENTS_ADDR`, e.g.
  `controller:7001`) instead of `POST /internal/runs/{id}/events`. Delivery stays synchronous
  (a request is released only after its events were handed over) and bounded (2 s). Without
  `CONTROLLER_EVENTS_ADDR` events are discarded, which the proxy logs at start.
- **Operations:** structured JSON logs (`log/slog`, `LOG_LEVEL`), graceful shutdown on
  SIGINT/SIGTERM (10 s), recovery and logging interceptors on the gRPC server.
- **Tests:** the handler harness sends events through the real gRPC sink to an in-memory fake
  controller; `control_test.go` covers the full cycle, every error reason and caller
  cancellation over gRPC (replacing the two HTTP admin tests). `go test -race` passes.

## gRPC routes (FR15, 11 December 2026)

Design: [docs/18-grpc-fault-injection.md](../../docs/18-grpc-fault-injection.md) (ADR-008).

- `GRPC_ROUTES="target@listen=host:port,..."` (e.g. `ledger@:9100=ledger:9200`) gives each gRPC
  target its own h2c listener (`grpc.go`). A stand may have only gRPC routes.
- The run logic is shared with HTTP (`handler.go`, `serve`). The gRPC-specific parts are: the
  `grpc_error` action (trailers-only answer, never forwarded), `drop_response_after_success` as a
  stream reset after `grpc-status: 0`, proxy refusals answered as gRPC `UNAVAILABLE`/`INTERNAL`,
  and `grpc_status` on every journal event of a gRPC route.
- `Activate` refuses `grpc_error` on an HTTP target and `http_error` on a gRPC target
  (`INVALID_INTERVENTION`).
- Unary calls only; request and response are buffered (1 MiB cap each).
