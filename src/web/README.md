# web

React UI; владелец Askhat.

Реализовано (React 18 + TypeScript + Vite 4, 14 ноября 2026): `src/web` — конфигурация сценария (встроенные примеры из `config/scenario.example.json` и `config/scenarios/multi-fault-demo.json`), запуск и отслеживание состояния (поллинг), таймлайн событий с parent_event_id (forwarded→dropped→повторный forwarded), сокращение (ddmin/sequential/dependency_aware) с реальными `accepted_intervention_ids`/`runs_used`/`stop_reason`, сравнение версий, экспорт JSON. Говорит напрямую с контроллером на `http://127.0.0.1:7000`, без мока и без сервера — CORS для localhost настроен на стороне controller.

Адрес контроллера по умолчанию `http://127.0.0.1:7000`. **На macOS порт 7000 занимает AirPlay Receiver** (ответ `Server: AirTunes`, 403): отключите его в системных настройках или опубликуйте порт контроллера иначе и задайте адрес: `VITE_API_BASE=http://127.0.0.1:7100 npm run dev`.

Запуск: `cd src/web && npm install && npm run dev` (нужен Node 18+: тесты используют глобальные `Response` и `AbortController`; Vite 4.x и React 18 при этом остаются прежними). Сборка: `npm run build`.

Проверено реальным запуском против живого стенда: основной путь (сценарий → запуск → ORIGINAL_FAILURE → таймлайн → reduce → export), а также нехэппи-пути (невалидный сценарий → видимая ошибка с correlation_id; STAND_BUSY 409). В процессе проверки найдена и исправлена реальная ошибка контракта: `POST /api/runs` не различал отсутствующее поле `active_intervention_ids` (= все вмешательства) и явный пустой список `[]` (= ноль активных вмешательств, нужно для базовой/исправленной версии в FR11) — исправлено в `src/controller/api.go`, покрыто тестом `tests/integration/integration_test.go:TestZeroActiveInterventions_RunsCleanBaseline`.

Не проверено: мобильная раскладка 390px и реальный UX-пилот с участниками (docs/08-ux.md) — визуально не тестировалось живыми пользователями.

Кросс-ревью DEMO-51 (21 ноября 2026, `docs/reviews/DEMO-51-web-ui-review.md`) добавило: фильтры таймлайна и вмешательство в деталях события (FR10); сравнение с digest/seed, повторами и без вывода «исправлено» до 3 запусков (FR11); экспорт с конфигурацией сценария и результатом сокращения для любого терминального состояния (FR12); отмену сокращения; защиту от `null` в ответах, дублей событий и повтора ключа идемпотентности.

Тесты: `npm test` (модульные тесты клиента и сквозной сценарий `<App/>` в jsdom против фейкового контроллера; нужен Node ≥ 18), `npm run typecheck`. Контрактный тест против живого стенда: `VITE_LIVE=1 VITE_API_BASE=http://127.0.0.1:7000 npm test -- api.live` (запускает реальные прогоны и сокращение, ~1 мин).

Контракт: docs/07-architecture.md. Приёмка: docs/06-requirements.md. UX-прототип находится отдельно в prototype/.

Запуск в Docker (с 7 декабря 2026): сервис `web` в `deploy/docker-compose.yml` собирает интерфейс (`deploy/Dockerfile.web`, Node 20) и отдаёт его через nginx на http://localhost:8080 (только 127.0.0.1). Адрес контроллера задаётся при сборке через `REPRO_API_BASE` (по умолчанию `http://127.0.0.1:7000`). После изменений в `src/web` пересоберите: `docker compose -f deploy/docker-compose.yml up -d --build web`.
