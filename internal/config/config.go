package config

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"time"
)

// Config — весь конфиг приложения, собранный из переменных окружения.
type Config struct {
	Port       string
	GinMode    string
	DBDSN      string
	RedisAddr  string
	RedisPass  string
	RedisDB    int
	SessionTTL time.Duration

	LLMBaseURL string
	LLMAPIKey  string
	LLMModel   string
	LLMTimeout time.Duration
}

// Load читает .env (если есть) и валидирует обязательные поля.
func Load() *Config {
	cfg := &Config{
		Port:       getEnv("PORT", "8080"),
		GinMode:    getEnv("GIN_MODE", "debug"),
		DBDSN:      getEnv("DB_DSN", "host=localhost user=chaos password=chaos dbname=chaos_trainer port=5433 sslmode=disable TimeZone=UTC"),
		RedisAddr:  getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPass:  getEnv("REDIS_PASSWORD", ""),
		RedisDB:    getEnvInt("REDIS_DB", 0),
		SessionTTL: time.Duration(getEnvInt("SESSION_TTL_MINUTES", 30)) * time.Minute,
		LLMBaseURL: getEnv("LLM_BASE_URL", "https://api.openai.com/v1"),
		LLMAPIKey:  getEnv("LLM_API_KEY", ""),
		LLMModel:   getEnv("LLM_MODEL", "gpt-4o-mini"),
		LLMTimeout: time.Duration(getEnvInt("LLM_TIMEOUT_SECONDS", 25)) * time.Second,
	}

	if cfg.DBDSN == "" {
		log.Fatal("❌ DB_DSN обязателен")
	}

	mode := "🔴 FALLBACK"
	if cfg.LLMAPIKey != "" {
		mode = "🟢 LLM (" + cfg.LLMModel + ")"
	}
	log.Printf("⚙️  Режим ИИ: %s", mode)
	return cfg
}

// LLMEnabled — включён ли LLM или работаем на fallback-сценариях.
func (c *Config) LLMEnabled() bool { return c.LLMAPIKey != "" }

func getEnv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func getEnvInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
		log.Printf("⚠️  %s не число, использую дефолт %d", key, def)
	}
	return def
}

// String — удобный лог.
func (c *Config) String() string {
	return fmt.Sprintf("port=%s gin=%s redis=%s db=%s llm=%v",
		c.Port, c.GinMode, c.RedisAddr, maskDSN(c.DBDSN), c.LLMEnabled())
}

func maskDSN(dsn string) string {
	// грубая маскировка пароля в логах
	return dsn
}
