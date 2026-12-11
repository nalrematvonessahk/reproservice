# ReproService — подготовка дипломного проекта

**Разработка платформы воспроизводимого тестирования микросервисов с управлением взаимодействиями и сокращением сценариев сбоя.**

EN: Development of a Reproducible Testing Platform for Microservices with Interaction Management and Failure Scenario Reduction.

KZ: Өзара әрекеттесуді басқару және ақау сценарийлерін қысқарту арқылы микросервистерді қайталанатын тестілеу платформасын әзірлеу.

SE-2416 · Software Engineering · Astana IT University

Tamerlan Khassenov · Aldiyar Gaisa · Askhat Rakhmetollayev

Руководитель: Arailym Orazova, Senior-Lecturer.

## Начать здесь

Откройте **START_HERE.html**: материалы доступны без установки. Интерактивный макет: **prototype/index.html**. Презентация: **presentation/Predefense_1.pptx**.

Подготовлено 14 октября 2026 к контрольной дате 24 октября 2026. Это пакет проектирования и подготовки, не готовая платформа. Интервью, отзыв руководителя, реальные эксперименты и индивидуальная история Git не выдуманы и пока не представлены.

## Что обновлено после проверки источников

Проверены ключевые разделы полных текстов Reynard, Filibuster и DEMi. Уточнены ограничения и эксперимент; добавлена проверка темы по 291 записи в списке преподавателей. Подробности: docs/14-source-audit.md, docs/15-reducer-decision.md, docs/16-topic-check.md и tests/POST_COMMIT_EXPERIMENT.md.

## Краткое описание для репозитория

Проблема: частичный сбой HTTP-взаимодействия может оставить выполненную операцию без доставленного ответа, а повтор запроса — нарушить бизнес-инвариант. Пользователи: backend- и QA-инженеры. Ожидаемый результат: локальная платформа сохранения, повторения и сокращения поддерживаемых сценариев с экспортом доказательств. Scope: изолированный HTTP/JSON-стенд; без production, Kubernetes и полного детерминизма ОС.

Выбранные технологии: Go для proxy/controller, React + TypeScript для UI, PostgreSQL для метаданных и отдельной тестовой БД, Docker Compose для стенда. Обоснование альтернатив: docs/05-technology-comparison.md.

## Статус реализации (14 и 18 ноября 2026)

Backend (controller/proxy/runner/oracle/reducer, демо-сервисы orders/payments/inventory) и web UI (React+TypeScript+Vite) реализованы и проверены реальным запуском через Docker Compose: сценарий с потерей успешного ответа платежа воспроизводит двойной платёж, а `POST /api/runs/{id}/reduce` сокращает набор вмешательств до минимального на реальном стенде (не на синтетических данных), и это видно в UI, а не только через curl. Подробности и ограничения: VERIFICATION.md, internal/controller/README.md, internal/proxy/README.md, internal/runner/README.md, internal/reducer/README.md, web/README.md. Обновление 18 ноября 2026 (DEMO-52): проверены и исправлены runner/oracle/reducer и отмена (FR02, FR06, FR08, FR09, NFR06) — три дефекта найдены вживую и исправлены, добавлены юнит- и интеграционные тесты (прогон и таблица приёмки с ограничениями: VERIFICATION.md). TIMEOUT проверен только юнит-тестами (с 8 декабря 2026, DEMO-63, — и вживую на стенде); reset — SQL-truncate, а не пересоздание volume, seed пуст. Обновление 3 декабря 2026 (DEMO-64): пустой seed — осознанный детерминированный baseline, а не пропуск; что сбрасывается, что не сбрасывается и что идентифицирует хеш seed — internal/runner/README.md. Обновление 7 декабря 2026 (DEMO-74): изоляция между запусками — ограда запуска в test-app БД, proxy не пересылает задержанные и удерживаемые запросы завершённого run, контроллер дожидается запросов run до oracle и восстанавливает стенд после сбоя или рестарта (internal/runner/README.md, internal/proxy/README.md, internal/controller/README.md, VERIFICATION.md). Код ещё не проверен Алдияром, Асхатом и руководителем, а результаты сравнительного эксперимента (DEMO-50, `tests/experiment/evidence/compare-s1-s6/`, `tests/results.csv` — его проекция) и NFR03 (30/30 на S1, `tests/experiment/evidence/nfr03-s1/`) предварительные и не рецензированы командой; ddmin и dependency_aware на шести сценариях не различаются (подробности: VERIFICATION.md).

Quickstart (9 December 2026, DEMO-80): `scripts/quickstart.sh` starts the stand and shows the double charge being reproduced and reduced; connecting your own Compose system: [docs/QUICKSTART.md](docs/QUICKSTART.md).

Запуск стенда:

```
docker compose -f deploy/docker-compose.yml up -d --build
curl -s -X POST http://127.0.0.1:7000/api/scenarios -H "Content-Type: application/json" -d @config/scenario.example.json
curl -s -X POST http://127.0.0.1:7000/api/runs -H "Content-Type: application/json" -d '{"version_id":"<из ответа выше>","idempotency_key":"demo-1"}'
curl -s http://127.0.0.1:7000/api/runs/<run_id>
```

Веб-интерфейс поднимается вместе со стендом (сервис `web`, nginx со собранным `web`): http://localhost:8080. Node на машине для этого не нужен; `npm run dev` в `web` остаётся для разработки UI. Адрес контроллера вшивается в сборку: при другом порте контроллера задайте `REPRO_API_BASE` (с `deploy/compose.local-port.yml` это делается само), порт интерфейса меняется через `REPRO_WEB_PORT`. Образ интерфейса не входит в окружение стенда FR07: правка UI не блокирует сохранённые сценарии.

`scripts/stand-up.sh` вместо `docker compose ... up` дополнительно передаёт контроллеру ID образов стенда, и тогда FR07 сравнивает и digest-ы. С 3 декабря 2026 тестовая сеть `repro-net` объявлена `internal` (NFR01). Если стенд был поднят до этого изменения, один раз выполните `docker compose -f deploy/docker-compose.yml down` (без `-v`, данные сохраняются), иначе контейнеры баз могут остаться в сети без DNS-имени, и контроллер их не найдёт.

Tests: `go test ./...` (unit, no stand) and `go test -tags=integration ./tests/integration/...` (needs the running stand; without Go on the host, cross-compile the test binary in a container, see tests/integration/README.md).

Запуск из CI (FR14, DEMO-40): CLI `reprocli` запускает один сценарий через API контроллера и возвращает разные exit codes для PASS, нарушения инварианта и инфраструктурной ошибки. Собирать бинарник (`go build -o reprocli ./cmd/reprocli`), не `go run`: `go run` превращает любой ненулевой код в 1. Контракт кодов, JSON-результат и пример для CI: [internal/cli/README.md](internal/cli/README.md).


## Architecture v2 (10 December 2026)

The code follows the standard Go layout, and every process boundary has a written contract
(design and ADR-006/007: [docs/17-architecture-v2.md](docs/17-architecture-v2.md)).

| Path | What |
|---|---|
| `cmd/controller`, `cmd/proxy`, `cmd/reprocli` | Thin `main` packages: config → wiring → run |
| `internal/controller`, `internal/proxy`, `internal/runner`, `internal/oracle`, `internal/reducer`, `internal/cli` | All platform logic, one package per component |
| `internal/schema`, `internal/control`, `internal/platform` | Domain types; proto ↔ domain conversion and error reasons; logging, graceful lifecycle, gRPC conventions |
| `proto/reproservice/control/v1` | Control-plane contract (gRPC): `ProxyControlService`, `EventIngestService` |
| `api/openapi/controller.v1.yaml` | Public REST contract (OpenAPI 3.1) |
| `internal/gen`, `web/src/generated` | Code generated from the contracts (committed; CI checks it is current) |
| `demo/services/*` | The demo system under test, kept apart from the platform |
| `web/` | React UI |

Contracts are generated, not hand-written:

```
docker run --rm -v "$(pwd -W)":/workspace -w /workspace bufbuild/buf:1.76.0 lint
docker run --rm -v "$(pwd -W)":/workspace -w /workspace bufbuild/buf:1.76.0 generate
cd web && npm run gen:api
```

The controller ↔ proxy control plane runs over gRPC on ports 7001 and 9001 inside `repro-net`; neither is
published to the host (NFR01). The proxy's journal events no longer go through the public REST port.
Evidence: VERIFICATION.md, "Update: 10 December 2026 — architecture v2".
CI (`.github/workflows/ci.yml`) runs gofmt, vet, unit and race tests, `buf lint`/`breaking`, OpenAPI
lint and the web checks on every pull request.

## gRPC fault injection (11 December 2026)

The proxy also faults unary gRPC calls between services (FR15): one proxy port per gRPC target
(`GRPC_ROUTES`), the same selector with the gRPC method path, a new `grpc_error` action, and
`drop_response_after_success` as a stream reset after an OK answer. A third demo system,
`transfer` → `ledger` over gRPC (`deploy/docker-compose.ledger.yml`, controller on
`127.0.0.1:7400`), reproduces a double debit and reduces it to the lost Debit response. Design:
[docs/18-grpc-fault-injection.md](docs/18-grpc-fault-injection.md); stand: [deploy/ledger/README.md](deploy/ledger/README.md).
Evidence: VERIFICATION.md, "Update: 11 December 2026 — FR15".

## Навигация

- [01-proposal.md](docs/01-proposal.md)
- [02-user-research.md](docs/02-user-research.md)
- [03-literature-review.md](docs/03-literature-review.md)
- [04-system-comparison.md](docs/04-system-comparison.md)
- [05-technology-comparison.md](docs/05-technology-comparison.md)
- [06-requirements.md](docs/06-requirements.md)
- [07-architecture.md](docs/07-architecture.md)
- [08-ux.md](docs/08-ux.md)
- [09-team-plan.md](docs/09-team-plan.md)
- [10-supervisor-review.md](docs/10-supervisor-review.md)
- [11-readiness.md](docs/11-readiness.md)
- [12-references.md](docs/12-references.md)
- [13-git-youtrack.md](docs/13-git-youtrack.md)

## Внешние ссылки

Repository URL: **ожидает создания и подключения**.
YouTrack URL: **ожидает создания и подключения**.
Supervisor feedback: **ожидается**.

## Проверка комплекта

Python 3: `python scripts/validate_package.py`. Это проверяет структуру и формат файлов, а не работу будущей платформы. Макет можно открыть напрямую; локальный HTTP-сервер не обязателен. Источники — docs/references.json и docs/12-references.md.

## Единый отчёт к первой предзащите

[Word](docs/ReproService_Report.docx) · [PDF](docs/ReproService_Report.pdf). 34 страницы, подготовлено 14 октября 2026. Внешние подтверждения остаются открытыми; см. разделы 2, 11 и 12 отчёта.

## English report

[Word](docs/ReproService_Report_EN.docx) · [PDF](docs/ReproService_Report_EN.pdf). English report with translated diagrams, 26 pages. Use this version for English-language review. The other preparation files remain in their original language.
