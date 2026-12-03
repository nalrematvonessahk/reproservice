# proxy

HTTP interception и scheduler; владелец Tamerlan.

Реализовано (Go, 14 ноября 2026): маршрутизация `/{target}/...` между демо-сервисами orders/payments/inventory, сопоставление по Selector (logical_operation+source+target+method+normalized_path+attempt), действия `delay`, `http_error` (синтез до upstream) и `drop_response_after_success` (upstream завершается, событие логируется, затем соединение с вызывающим обрывается — реализовано через hijack соединения). Редактирование Authorization/Cookie/Set-Cookie перед логированием. Admin API (`/admin/runs/{run_id}/activate|deactivate`) ограничивает действие вмешательств текущим активным запуском. Проверено реальным прогоном: события `forwarded`→`dropped`(parent_event_id)→повторный `forwarded` видны в `GET /api/runs/{id}/events`.

Обновление 18 ноября 2026 (DEMO-52): `DELETE /admin/runs/{run_id}/activate` теперь отвечает `{"status":"deactivated","fired":{"<intervention_id>":<число срабатываний селектора>}}` — для каждого активированного вмешательства возвращается, сколько раз его селектор совпал за запуск (0, если не совпал). Контроллер трактует число, не равное 1, как INAPPLICABLE (FR03). Юнит-тесты: `src/proxy/fired_test.go` (2); вживую проверено сценарием с селектором, который никогда не срабатывает (INAPPLICABLE вместо PASS). Прочее поведение proxy не менялось.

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
