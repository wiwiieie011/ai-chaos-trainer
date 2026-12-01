package repository

import (
	"errors"
	"fmt"
	"time"

	"ai-chaos-trainer/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Postgres — обёртка над *gorm.DB.
type Postgres struct {
	db *gorm.DB
}

// NewPostgres подключается, делает миграции и возвращает репозиторий.
func NewPostgres(dsn string) (*Postgres, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("postgres connect: %w", err)
	}
	if err := db.AutoMigrate(&models.Scenario{}, &models.Attempt{}); err != nil {
		return nil, fmt.Errorf("automigrate: %w", err)
	}
	return &Postgres{db: db}, nil
}

// SeedScenarios — идемпотентная вставка дефолтных сценариев.
func (p *Postgres) SeedScenarios(scenarios []models.Scenario) error {
	for _, s := range scenarios {
		var count int64
		if err := p.db.Model(&models.Scenario{}).
			Where("title = ?", s.Title).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if err := p.db.Create(&s).Error; err != nil {
			return fmt.Errorf("seed %q: %w", s.Title, err)
		}
	}
	return nil
}

// ListScenarios — все сценарии в порядке создания.
func (p *Postgres) ListScenarios() ([]models.Scenario, error) {
	var out []models.Scenario
	err := p.db.Order("id ASC").Find(&out).Error
	return out, err
}

// GetScenario — по id, ошибка gorm.ErrRecordNotFound, если нет.
func (p *Postgres) GetScenario(id uint) (*models.Scenario, error) {
	var s models.Scenario
	err := p.db.First(&s, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &s, err
}

// CreateScenario — вставка (используется для LLM-генерации).
func (p *Postgres) CreateScenario(s *models.Scenario) error {
	return p.db.Create(s).Error
}

// CreateAttempt — записать попытку.
func (p *Postgres) CreateAttempt(a *models.Attempt) error {
	return p.db.Create(a).Error
}

// GetStats — агрегация попыток по пользователю.
func (p *Postgres) GetStats(userName string) (*models.StatsResponse, error) {
	var attempts []models.Attempt
	if err := p.db.Where("user_name = ?", userName).
		Order("created_at DESC").Find(&attempts).Error; err != nil {
		return nil, err
	}

	res := &models.StatsResponse{
		UserName:      userName,
		TotalAttempts: len(attempts),
	}

	if len(attempts) == 0 {
		return res, nil
	}

	// Разбивка по категориям через join к scenarios.
	catAgg := map[string]*models.CategoryStat{}
	var totalScore int
	for _, a := range attempts {
		var sc models.Scenario
		if err := p.db.Select("category").First(&sc, a.ScenarioID).Error; err != nil {
			continue
		}
		cs, ok := catAgg[sc.Category]
		if !ok {
			cs = &models.CategoryStat{Category: sc.Category}
			catAgg[sc.Category] = cs
		}
		cs.Attempts++
		if a.IsSuccess {
			cs.Solved++
			res.SolvedCount++
		}
		cs.AvgScore += float64(a.Score)
		totalScore += a.Score
	}

	for _, cs := range catAgg {
		if cs.Attempts > 0 {
			cs.AvgScore = cs.AvgScore / float64(cs.Attempts)
		}
		res.ByCategory = append(res.ByCategory, *cs)
		if cs.AvgScore < 60 {
			res.WeakCategories = append(res.WeakCategories, cs.Category)
		}
	}
	res.AverageScore = float64(totalScore) / float64(len(attempts))

	return res, nil
}

// Now — helper для избежания дублирования time.Now в тестах.
func (p *Postgres) Now() time.Time { return time.Now() }
