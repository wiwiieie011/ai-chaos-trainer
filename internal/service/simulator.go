package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"ai-chaos-trainer/internal/models"
	"ai-chaos-trainer/internal/repository"

	"github.com/google/uuid"
)

// Simulator — фасад бизнес-логики.
type Simulator struct {
	pg    *repository.Postgres
	redis *repository.SessionRepo
	llm   *LLMService
}

// NewSimulator — конструктор.
func NewSimulator(pg *repository.Postgres, redis *repository.SessionRepo, llm *LLMService) *Simulator {
	return &Simulator{pg: pg, redis: redis, llm: llm}
}

// ────────────────────────────────────────────────────────────────
// Публичные операции
// ────────────────────────────────────────────────────────────────

// StartSession — создаёт сессию в Redis.
func (s *Simulator) StartSession(ctx context.Context, scenarioID uint, userName string) (*models.StartSessionResponse, error) {
	sc, err := s.pg.GetScenario(scenarioID)
	if err != nil {
		return nil, err
	}
	if sc == nil {
		return nil, errors.New("сценарий не найден")
	}

	sessionID := uuid.NewString()
	sess := &models.Session{
		ScenarioID:  scenarioID,
		UserName:    userName,
		Health:      InitialHealth,
		HintsUsed:   0,
		StartedAt:   time.Now().UTC(),
		ChatHistory: []models.ChatMessage{},
	}
	if err := s.redis.Create(ctx, sessionID, sess); err != nil {
		return nil, err
	}

	return &models.StartSessionResponse{
		SessionID:   sessionID,
		Scenario:    *sc,
		Health:      sess.Health,
		InitialLogs: sc.InitialLogs,
		SessionTTL:  s.redis.TTL(),
		StartedAt:   sess.StartedAt.Format(time.RFC3339),
	}, nil
}

// RequestExtraLogs — снимает 10% здоровья за скрытые логи.
func (s *Simulator) RequestExtraLogs(ctx context.Context, sessionID string) (*models.RequestLogsResponse, error) {
	sess, err := s.redis.Get(ctx, sessionID)
	if err != nil || sess == nil {
		return nil, errors.New("сессия не найдена или истекла")
	}

	sc, err := s.pg.GetScenario(sess.ScenarioID)
	if err != nil || sc == nil {
		return nil, errors.New("сценарий не найден")
	}

	if sess.ExtraLogsUnlocked {
		return &models.RequestLogsResponse{
			HiddenLogs: sc.HiddenLogs,
			NewHealth:  sess.Health,
			Message:    "Глубокие логи уже запрошены ранее.",
		}, nil
	}

	sess.ExtraLogsUnlocked = true
	sess.Health = ApplyDamage(sess.Health, ExtraLogsPenalty)
	if err := s.redis.Update(ctx, sessionID, sess); err != nil {
		return nil, err
	}
	return &models.RequestLogsResponse{
		HiddenLogs: sc.HiddenLogs,
		NewHealth:  sess.Health,
		Message:    "Получены глубокие логи. Сервер потерял 10% здоровья за нагрузку.",
	}, nil
}

// AskMentor — вопрос ИИ-напарнику.
func (s *Simulator) AskMentor(
	ctx context.Context,
	sessionID string,
	request models.HintRequest,
) (*models.HintResponse, error) {
	sess, err := s.redis.Get(ctx, sessionID)
	if err != nil || sess == nil {
		return nil, errors.New("сессия не найдена или истекла")
	}

	sc, err := s.pg.GetScenario(sess.ScenarioID)
	if err != nil || sc == nil {
		return nil, errors.New("сценарий не найден")
	}

	// Сохраняем вопрос пользователя в истории.
	sess.ChatHistory = append(sess.ChatHistory, models.ChatMessage{
		Role:    "user",
		Content: request.Message,
	})

	logs := append([]string{}, request.Logs...)
	if len(logs) == 0 {
		logs = append(logs, sc.InitialLogs...)
		if sess.ExtraLogsUnlocked {
			logs = append(logs, sc.HiddenLogs...)
		}
	}
	if len(logs) > 200 {
		logs = logs[len(logs)-200:]
	}
	if len(request.EditorCode) > 20000 {
		request.EditorCode = request.EditorCode[:20000]
	}
	request.Metrics.Status = strings.TrimSpace(request.Metrics.Status)
	if len(request.Metrics.Status) > 32 {
		request.Metrics.Status = request.Metrics.Status[:32]
	}

	llmCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	reply, err := s.llm.MentorReply(llmCtx, sess.ChatHistory, sc, logs, request.EditorCode, request.Metrics, sess.Health)
	if err != nil {
		log.Printf("mentor err: %v", err)
		reply = fmt.Sprintf(
			"KotAn сейчас недоступен, поэтому не могу разобрать вопрос автоматически. Текущие показатели: статус %s, CPU %.1f%%, latency %.1f ms, health %d%%. Сопоставь их с логами и кодом: какой симптом лучше всего указывает на первопричину?",
			request.Metrics.Status, request.Metrics.CPU, request.Metrics.Latency, sess.Health,
		)
		sess.ChatHistory = append(sess.ChatHistory, models.ChatMessage{Role: "assistant", Content: reply})
		if saveErr := s.redis.Update(ctx, sessionID, sess); saveErr != nil {
			return nil, fmt.Errorf("не удалось сохранить историю чата: %w", saveErr)
		}
		return &models.HintResponse{Reply: reply, HintsUsed: sess.HintsUsed, NewHealth: sess.Health}, nil
	}

	sess.ChatHistory = append(sess.ChatHistory, models.ChatMessage{
		Role:    "assistant",
		Content: reply,
	})
	sess.HintsUsed++
	sess.Health = ApplyDamage(sess.Health, HintPenalty)

	if err := s.redis.Update(ctx, sessionID, sess); err != nil {
		return nil, err
	}

	return &models.HintResponse{
		Reply:     reply,
		HintsUsed: sess.HintsUsed,
		NewHealth: sess.Health,
	}, nil
}

// Submit — проверить фикс, записать попытку, вернуть Post-Mortem.
func (s *Simulator) Submit(ctx context.Context, sessionID, solution string) (*models.SubmitResponse, error) {
	sess, err := s.redis.Get(ctx, sessionID)
	if err != nil || sess == nil {
		return nil, errors.New("сессия не найдена или истекла")
	}

	sc, err := s.pg.GetScenario(sess.ScenarioID)
	if err != nil || sc == nil {
		return nil, errors.New("сценарий не найден")
	}

	llmCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	verdict, err := s.llm.JudgeSolution(llmCtx, sc, solution)
	if err != nil {
		verdict = fallbackJudge(sc, solution)
	}

	timeSpent := int(time.Since(sess.StartedAt).Seconds())
	if timeSpent < 0 {
		timeSpent = 0
	}

	newHealth := sess.Health
	if verdict.IsSuccess {
		newHealth = 100
	} else {
		// неверная попытка — минус 15% здоровья
		newHealth = ApplyDamage(sess.Health, WrongAttemptPenalty)
	}

	// Записываем попытку в Postgres.
	attempt := &models.Attempt{
		UserName:     sess.UserName,
		ScenarioID:   sc.ID,
		UserSolution: solution,
		IsSuccess:    verdict.IsSuccess,
		Score:        verdict.Score,
		Feedback:     verdict.DetailedReview,
		TimeSpentSec: timeSpent,
	}
	if err := s.pg.CreateAttempt(attempt); err != nil {
		log.Printf("attempt insert err: %v", err)
	}

	// Обновляем сессию.
	sess.Health = newHealth
	sess.Solution = solution
	if verdict.IsSuccess {
		// Успех — сессию можно закрыть, но оставим на 2 минуты для UX.
		_ = s.redis.Update(ctx, sessionID, sess)
	} else if newHealth <= 0 {
		_ = s.redis.Delete(ctx, sessionID)
	} else {
		_ = s.redis.Update(ctx, sessionID, sess)
	}

	lessons := buildLessons(sc)
	return &models.SubmitResponse{
		IsSuccess:      verdict.IsSuccess,
		Score:          verdict.Score,
		NewHealth:      newHealth,
		DetailedReview: verdict.DetailedReview,
		TimeSpentSec:   timeSpent,
		PostMortem: models.PostMortem{
			RootCause:      sc.Description,
			BrokenCode:     sc.BrokenCode,
			ReferenceFix:   sc.ReferenceFix,
			UserSolution:   solution,
			Explanation:    sc.Explanation,
			LessonsLearned: lessons,
		},
	}, nil
}

// GetStats — обёртка над репозиторием.
func (s *Simulator) GetStats(userName string) (*models.StatsResponse, error) {
	return s.pg.GetStats(userName)
}

// GenerateScenario — обёртка над LLM с сохранением.
func (s *Simulator) GenerateScenario(ctx context.Context, topic, difficulty string) (*models.Scenario, error) {
	existing, err := s.pg.ListScenarios()
	if err != nil {
		return nil, fmt.Errorf("list existing scenarios: %w", err)
	}
	titles := make([]string, 0, len(existing))
	for _, scenario := range existing {
		titles = append(titles, scenario.Title)
	}

	sc, err := s.llm.GenerateScenario(ctx, topic, difficulty, titles)
	if err != nil {
		return nil, err
	}
	if err := s.pg.CreateScenario(sc); err != nil {
		return nil, fmt.Errorf("save scenario: %w", err)
	}
	return sc, nil
}

// ────────────────────────────────────────────────────────────────
// Чистые функции (тестируются юнит-тестами)
// ────────────────────────────────────────────────────────────────

const (
	InitialHealth       = 100
	ExtraLogsPenalty    = 10
	HintPenalty         = 5
	WrongAttemptPenalty = 15
	HealthTickSeconds   = 30 // каждый тик — потеря 1% (условно)
	HealthTickPenalty   = 1
)

// ApplyDamage — уменьшает здоровье, не опуская ниже 0.
func ApplyDamage(health, damage int) int {
	if damage < 0 {
		damage = 0
	}
	h := health - damage
	if h < 0 {
		h = 0
	}
	return h
}

// ApplyTimeDecay — сколько процентов здоровья утечёт за N секунд.
func ApplyTimeDecay(health, elapsedSec int) int {
	if elapsedSec <= 0 {
		return health
	}
	ticks := elapsedSec / HealthTickSeconds
	damage := ticks * HealthTickPenalty
	return ApplyDamage(health, damage)
}

// ValidateSolution — базовая валидация фикса ученика.
func ValidateSolution(solution string) error {
	s := strings.TrimSpace(solution)
	if s == "" {
		return errors.New("решение не может быть пустым")
	}
	if len(s) < 10 {
		return errors.New("решение слишком короткое (минимум 10 символов)")
	}
	if len(s) > 20000 {
		return errors.New("решение слишком длинное (максимум 20 000 символов)")
	}
	return nil
}

func buildLessons(sc *models.Scenario) []string {
	switch sc.Category {
	case "SQL":
		return []string{
			"Всегда проверяй план выполнения (EXPLAIN ANALYZE) для запросов, которые греют прод.",
			"Индекс должен покрывать и фильтр (WHERE), и сортировку (ORDER BY).",
		}
	case "Security":
		return []string{
			"Никогда не собирай SQL через fmt.Sprintf/конкатенацию с пользовательским вводом.",
			"Используй prepared statements / плейсхолдеры ($1, ?) — это стандарт.",
		}
	default:
		return []string{
			"Каждая горутина должна иметь владельца и путь к завершению.",
			"Ограничивай конкурентность через семафор / errgroup.SetLimit.",
		}
	}
}
