package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ai-chaos-trainer/internal/config"
	"ai-chaos-trainer/internal/handler"
	"ai-chaos-trainer/internal/models"
	"ai-chaos-trainer/internal/repository"
	"ai-chaos-trainer/internal/service"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Printf("⚠️ .env не найден; используются системные переменные окружения: %v", err)
	}

	seedOnly := flag.Bool("seed", false, "Только сидирование сценариев и выход")
	flag.Parse()

	cfg := config.Load()
	log.Printf("📦 Конфиг: %s", cfg)

	pg, err := repository.NewPostgres(cfg.DBDSN)
	if err != nil {
		log.Fatalf("❌ Postgres: %v", err)
	}
	log.Println("✅ Postgres подключён, миграции выполнены")

	if err := pg.SeedScenarios(defaultScenarios()); err != nil {
		log.Fatalf("❌ Сидирование: %v", err)
	}
	log.Println("✅ Сидирование сценариев завершено")

	if *seedOnly {
		log.Println("🏁 --seed: выходим")
		return
	}

	redisRepo, err := repository.NewSessionRepo(cfg.RedisAddr, cfg.RedisPass, cfg.RedisDB, cfg.SessionTTL)
	if err != nil {
		log.Fatalf("❌ Redis: %v", err)
	}
	defer redisRepo.Close()
	log.Println("✅ Redis подключён")

	llm := service.NewLLMService(cfg)
	sim := service.NewSimulator(pg, redisRepo, llm)
	api := handler.NewAPI(sim, pg)

	gin.SetMode(cfg.GinMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		AllowCredentials: false,
		MaxAge:           12 * time.Hour,
	}))
	api.Register(r)

	srv := &httpServer{addr: ":" + cfg.Port, engine: r}
	go func() {
		log.Printf("🚀 AI Chaos Trainer → http://localhost:%s", cfg.Port)
		if err := srv.start(); err != nil {
			log.Fatalf("❌ HTTP: %v", err)
		}
	}()

	// Graceful shutdown.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("🛑 Останавливаемся...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.shutdown(ctx)
}

// ────────────────────────────────────────────────────────────────
// Сидирование сценариев
// ────────────────────────────────────────────────────────────────

func defaultScenarios() []models.Scenario {
	return []models.Scenario{
		// 1) Утечка горутин / памяти
		{
			Title:      "Утечка горутин в фоновом воркере",
			Category:   "Backend",
			Difficulty: "Middle",
			Description: "Память сервиса растёт на ~50 МБ/час, алерт: goroutines > 5000, " +
				"периодические OOMKilled в проде.",
			BrokenCode: `package worker

import "context"

func process(ctx context.Context, items <-chan Item) {
    for it := range items {
        go func() {
            result := heavyCall(it)
            _ = result
        }()
    }
}`,
			InitialLogs: models.LogLines{
				"12:00:01 WARN runtime: goroutines=4123 heap=487MB",
				"12:00:02 WARN runtime: goroutines=4980 heap=533MB",
				"12:00:03 ERROR OOMKilled by kubelet (limit 512Mi)",
				"12:00:04 INFO restart pod worker-7d4f",
				"12:00:05 WARN runtime: goroutines=1024 heap=128MB",
			},
			HiddenLogs: models.LogLines{
				"12:00:10 INFO pprof/goroutine: 4890 goroutines blocked on chan receive in heavyCall",
				"12:00:11 INFO stack: worker.process → go func → heavyCall → <-responseCh",
				"12:00:12 INFO каждые 1000 запросов создаётся +1000 горутин, не завершаются",
			},
			ReferenceFix: `func process(ctx context.Context, items <-chan Item) {
    var wg sync.WaitGroup
    sem := make(chan struct{}, 8)
    for it := range items {
        wg.Add(1)
        sem <- struct{}{}
        go func(it Item) {
            defer wg.Done()
            defer func() { <-sem }()
            _ = heavyCall(it)
        }(it)
    }
    wg.Wait()
}`,
			Explanation: "Горутины создаются без ограничения и без ожидания. " +
				"Каждая висит на chan receive, память копится. " +
				"Решение — sync.WaitGroup + семафор для ограничения конкурентности.",
		},

		// 2) Медленный SQL без индекса
		{
			Title:      "Медленный SQL-запрос без индекса",
			Category:   "SQL",
			Difficulty: "Junior",
			Description: "p99 latency /api/orders вырос с 80 мс до 4.2 с, " +
				"в логах массовые context deadline exceeded.",
			BrokenCode: `SELECT id, user_id, total, created_at
FROM orders
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT 50;`,
			InitialLogs: models.LogLines{
				"12:00:01 INFO request GET /api/orders p99=4200ms",
				"12:00:02 WARN slow query detected: 4180ms",
				"12:00:03 WARN pg_stat_activity: active=42 idle=0",
				"12:00:04 ERROR context deadline exceeded (query did not finish)",
				"12:00:05 ERROR handler /api/orders: 500 timeout",
			},
			HiddenLogs: models.LogLines{
				"12:00:10 INFO explain analyze: Seq Scan on orders (cost=0.00..18240.00 rows=1 width=64) (actual time=4180ms)",
				"12:00:11 INFO index scan not used; no index on (user_id, created_at)",
				"12:00:12 INFO table orders size: 8_000_000 rows",
			},
			ReferenceFix: `CREATE INDEX idx_orders_user_created
    ON orders (user_id, created_at DESC);`,
			Explanation: "Запрос фильтрует по user_id и сортирует по created_at, " +
				"но нет составного индекса. Postgres делает Seq Scan по 8 млн строк " +
				"и сортировку в памяти — отсюда 4 секунды.",
		},

		// 3) SQL-инъекция
		{
			Title:      "SQL-инъекция в /api/user",
			Category:   "Security",
			Difficulty: "Senior",
			Description: "В логах — подозрительные запросы с кавычками и OR 1=1. " +
				"Один запрос вернул 1240 строк вместо 1.",
			BrokenCode: `func getUser(userID string) (*User, error) {
    query := fmt.Sprintf("SELECT id, email, role FROM users WHERE id = '%s'", userID)
    row := db.QueryRow(query)
    // ...
}`,
			InitialLogs: models.LogLines{
				"12:00:01 INFO GET /api/user?id=1",
				"12:00:02 WARN suspicious input: id=1' OR '1'='1",
				"12:00:03 ERROR db query returned 1240 rows for /api/user (expected 1)",
				"12:00:04 INFO GET /api/user?id=1;DROP TABLE sessions;--",
			},
			HiddenLogs: models.LogLines{
				"12:00:10 ERROR stack: query=SELECT id, email, role FROM users WHERE id = '1' OR '1'='1'",
				"12:00:11 INFO db driver: raw query executed without placeholders",
			},
			ReferenceFix: `func getUser(userID string) (*User, error) {
    row := db.QueryRow("SELECT id, email, role FROM users WHERE id = $1", userID)
    // ...
}`,
			Explanation: "userID подставляется в SQL через fmt.Sprintf — прямая инъекция. " +
				"Нужно использовать плейсхолдеры ($1 / ?) или prepared statements, " +
				"никогда не собирать запрос конкатенацией.",
		},
	}
}

// httpServer — тонкая обёртка, чтобы не тащить context в main пакет отдельно.
type httpServer struct {
	addr   string
	engine *gin.Engine
	srv    *serverImpl
}

func (h *httpServer) start() error {
	return h.engine.Run(h.addr)
}

func (h *httpServer) shutdown(ctx context.Context) error {
	if h.srv != nil {
		return h.srv.shutdown(ctx)
	}
	return nil
}

// serverImpl — заглушка для будущего graceful shutdown (Gin без встроенного).
// Оставлено минимально: в MVP не критично, но интерфейс есть.
type serverImpl struct{}

func (s *serverImpl) shutdown(ctx context.Context) error { return nil }
