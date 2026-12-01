# AI Chaos Trainer — правила проекта для ИИ-агентов и людей

## 1. Что это

**AI Chaos Trainer** — веб-тренажёр для разработчиков: пользователь получает
сгенерированный инцидент в «проде» (сломанный код, логи, деградирующие метрики),
за ограниченное время расследует причину с помощью логов и ИИ-напарника
и присылает исправленный код/SQL. После успешного фикса показывается Post-Mortem
со сравнением «Было / Стало».

Стек:
- **Backend:** Go + Gin + GORM + PostgreSQL + Redis
- **LLM:** OpenAI-совместимый Chat Completions API (`LLM_BASE_URL`, `LLM_API_KEY`, `LLM_MODEL`) + Fallback на локальные сценарии
- **Frontend:** HTML5 + Tailwind CDN + Vanilla JS (без сборщиков), раздаётся самим Gin из `web/`
- **Инфраструктура:** docker-compose (postgres:16-alpine, redis:7-alpine), Makefile

## 2. Архитектура и слои

Строгая однонаправленная зависимость:

```
handler  →  service  →  repository  →  (PostgreSQL / Redis)
```

- **`internal/handler`** — только HTTP: парсинг запроса, валидация DTO,
  вызов сервиса, сериализация ответа. **Никакой бизнес-логики и SQL.**
- **`internal/service`** — вся бизнес-логика: расчёт `health`, таймер,
  проверка фикса, промпты к LLM, fallback-эвристики.
- **`internal/repository`** — доступ к данным. `postgres.go` — GORM-модели,
  `redis.go` — сессия инцидента (JSON, TTL 30 минут).
- **`internal/models`** — GORM-модели и DTO, общие для слоёв.
- **`internal/config`** — единая точка чтения `.env` (godotenv).
- **`cmd/server/main.go`** — сборка графа зависимостей: config → postgres → redis
  → repository → service → handler → Gin.

### Поток данных: старт сессии

```
POST /api/sessions/start
  → handler: валидация body
  → service.StartSession: берёт Scenario из Postgres
  → repository.Redis: SET session:{id} {...} EX 1800
  → ответ: session_id, broken_code, initial_logs, health=100, timer
```

### Поток данных: сабмит фикса

```
POST /api/sessions/:id/submit
  → service.Submit: читает сессию из Redis
  → LLM (или fallback-эвристика) → is_success, score, review
  → repository.Postgres: INSERT INTO attempts
  → repository.Redis: DEL session:{id} (или обновление health)
  → ответ: is_success, new_health, detailed_review, post_mortem
```

## 3. Правила работы с LLM

1. **Все промпты живут ТОЛЬКО в `internal/service/llm_service.go`** как Go-константы.
   Никаких inline-промптов в хендлерах.
2. Каждый вызов LLM **обязан** иметь таймаут (`http.Client{Timeout: 25 * time.Second}`)
   и fallback при любой ошибке (сеть, 4xx/5xx, пустой ответ, невалидный JSON).
3. Ответ модели для генерации сценария/проверки фикса **всегда парсится как JSON**
   (используем `response_format: {"type":"json_object"}` и `json.Unmarshal` в строгую структуру).
   При ошибке парсинга — fallback.
4. **Ментор не имеет права давать готовый ответ.** В системном промпте ментора
   прописано: «не выдавай финальный фикс, задавай наводящие вопросы». Если модель
   всё же спалила ответ — это не баг, а риск; но запрет в промпте обязателен.
5. Fallback-режим активируется если:
   - `LLM_API_KEY == ""`, или
   - запрос к API упал / вернул невалидный JSON, или
   - сработал таймаут.
6. Модель по умолчанию — `gpt-4o-mini` (настраивается через `LLM_MODEL`).

## 4. Схема данных

### PostgreSQL (GORM, auto-migrate при старте)

| Таблица     | Поля |
|-------------|------|
| `scenarios` | `ID, Title, Category, Difficulty, Description, BrokenCode, InitialLogs (JSONB), HiddenLogs (JSONB), ReferenceFix, Explanation, IsGenerated, CreatedAt` |
| `attempts`  | `ID, UserName, ScenarioID, UserSolution, IsSuccess, Score, Feedback, TimeSpentSec, CreatedAt` |

### Redis

Ключ `session:{uuid}` → JSON:

```json
{
  "scenario_id": 1,
  "user_name": "alice",
  "health": 100,
  "hints_used": 0,
  "extra_logs_unlocked": false,
  "chat_history": [{"role":"user","content":"..."}],
  "started_at": "2025-01-01T12:00:00Z",
  "solution": ""
}
```

TTL — **30 минут**, обновляется на каждом обращении к сессии.

## 5. Как добавить новый сценарий (seed-данные)

1. Открой `cmd/server/main.go` → функцию `seedScenarios`.
2. Добавь в срез `[]models.Scenario{...}` новую запись:
   - `InitialLogs` / `HiddenLogs` — **JSON-строка с массивом строк**, например
     `'["12:00:01 ERROR dial tcp: i/o timeout", "12:00:02 WARN retry 3/5"]'`
   - `BrokenCode` — фрагмент с явным багом (Go/SQL/JS)
   - `ReferenceFix` — минимальное корректное исправление
   - `Explanation` — разбор первопричины в 2–4 предложениях
3. Убедись, что `Category` ∈ `Backend | SQL | Security`,
   `Difficulty` ∈ `Junior | Middle | Senior`.
4. Запусти `make seed` — сидирование идемпотентно по `Title`
   (существующие сценарии не перезаписываются).

## 6. Правила UI/UX

- Тёмная тема (Monitoring / Terminal aesthetic), Tailwind через CDN.
- Три экрана: **Выбор миссии → Пульт дежурного → Post-Mortem**.
- Никакой инструкции пользователю: интерфейс самообъясняющий.
- Цвета статусов: `CRITICAL` — красный, `DEGRADED` — жёлтый, `RECOVERED` — зелёный.
- Все тексты интерфейса — на русском, код и логи — на английском.

## 7. Команды (обязательный цикл)

```bash
# 1. Поднять инфраструктуру (PostgreSQL + Redis)
make docker-up

# 2. Скопировать конфиг и при необходимости вписать LLM_API_KEY
cp .env.example .env

# 3. Прогнать автотесты и статический анализ (ОБЯЗАТЕЛЬНО после любых изменений)
make test    # go test ./...
make vet     # go vet ./...
make lint    # gofmt -l + go vet

# 4. Запустить сервер (миграции + сидирование автоматически)
make run

# 5. Открыть http://localhost:8080
```

### Обязательный чек-лист перед коммитом

- [ ] `make fmt` — форматирование
- [ ] `make vet` — 0 предупреждений
- [ ] `make test` — все тесты зелёные
- [ ] Ручной smoke-тест: `GET /api/scenarios` → `POST /api/sessions/start` → `POST /api/sessions/:id/submit`

## 8. Ограничения и конвенции

- **Никаких `// TODO: implement`** — код в репозитории всегда рабочий.
- Секреты — только через `.env` (в git попадает лишь `.env.example`).
- Время в DTO — ISO-8601 (RFC3339).
- Все ошибки API — единый формат: `{"error": "сообщение"}` + корректный HTTP-код.
- CORS: разрешён `*` (хакатон-MVP; в проде — белый список).
- Redis-сессии не переживают рестарт Redis — это допустимо, при потере сессии
  клиент получает `404` и возвращается на экран выбора миссии.

## 9. Структура каталогов

```
cmd/server/main.go          — точка входа, миграции, seed, Gin
internal/config/            — env → Config
internal/models/            — GORM-модели, DTO
internal/repository/        — postgres.go, redis.go
internal/service/           — llm_service.go, simulator.go, *_test.go
internal/handler/           — api.go (REST + раздача статики)
web/                        — index.html, app.js (раздаются Gin из /)
```