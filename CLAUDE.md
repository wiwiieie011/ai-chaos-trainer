# CLAUDE.md

Этот файл — обязательное чтение для ИИ-агентов (Claude, Cursor, Copilot и др.),
работающих с репозиторием **AI Chaos Trainer**.

**Полные правила, архитектура, промпты и чек-лист — в [`AGENTS.md`](./AGENTS.md).**

Краткая выжимка:

1. **Стек:** Go + Gin + GORM + PostgreSQL + Redis, фронт — Vanilla JS + Tailwind CDN.
2. **Слои:** `handler → service → repository`. Бизнес-логика только в `service`.
3. **Промпты LLM** — только в `internal/service/llm_service.go`, всегда с таймаутом
   и fallback-эвристикой.
4. **После любых изменений обязательно:**
   ```bash
   make fmt && make vet && make test
   ```
5. **Запрещено:** заглушки `// TODO: implement`, SQL вне `repository`,
   inline-промпты вне `llm_service.go`, секреты в коде.
6. **Запуск:** `make docker-up` → `cp .env.example .env` → `make run` → http://localhost:8080

См. полный текст правил: [AGENTS.md](./AGENTS.md).