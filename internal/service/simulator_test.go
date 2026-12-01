package service

import (
	"strings"
	"testing"

	"ai-chaos-trainer/internal/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ────────────────────────────────────────────────────────────────
// ApplyDamage
// ────────────────────────────────────────────────────────────────

func TestApplyDamage(t *testing.T) {
	cases := []struct {
		name   string
		health int
		damage int
		want   int
	}{
		{"no damage", 100, 0, 100},
		{"typical hit", 100, 10, 90},
		{"exactly zero", 10, 10, 0},
		{"overkill clamps to 0", 5, 50, 0},
		{"negative damage is ignored", 80, -10, 80},
		{"already dead", 0, 10, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ApplyDamage(tc.health, tc.damage))
		})
	}
}

// ────────────────────────────────────────────────────────────────
// ApplyTimeDecay
// ────────────────────────────────────────────────────────────────

func TestApplyTimeDecay(t *testing.T) {
	cases := []struct {
		name    string
		health  int
		elapsed int
		want    int
	}{
		{"no time passed", 100, 0, 100},
		{"negative elapsed", 100, -5, 100},
		{"less than one tick", 100, 20, 100},
		{"exactly one tick", 100, HealthTickSeconds, 100 - HealthTickPenalty},
		{"three ticks", 100, HealthTickSeconds * 3, 100 - HealthTickPenalty*3},
		{"clamps at zero", 2, HealthTickSeconds * 10, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ApplyTimeDecay(tc.health, tc.elapsed))
		})
	}
}

// ────────────────────────────────────────────────────────────────
// ValidateSolution
// ────────────────────────────────────────────────────────────────

func TestValidateSolution(t *testing.T) {
	t.Run("empty rejected", func(t *testing.T) {
		err := ValidateSolution("")
		require.Error(t, err)
	})
	t.Run("whitespace rejected", func(t *testing.T) {
		err := ValidateSolution("    \n\t  ")
		require.Error(t, err)
	})
	t.Run("too short rejected", func(t *testing.T) {
		err := ValidateSolution("SELECT 1")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "слишком короткое")
	})
	t.Run("too long rejected", func(t *testing.T) {
		err := ValidateSolution(strings.Repeat("a", 20001))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "слишком длинное")
	})
	t.Run("valid passes", func(t *testing.T) {
		err := ValidateSolution(`CREATE INDEX idx ON orders(user_id, created_at DESC);`)
		require.NoError(t, err)
	})
}

// ────────────────────────────────────────────────────────────────
// fallbackJudge — проверяем, что эталонный фикс проходит порог
// ────────────────────────────────────────────────────────────────

func TestFallbackJudge_ReferenceFixSucceeds(t *testing.T) {
	sc := &models.Scenario{
		Category:     "SQL",
		ReferenceFix: "CREATE INDEX idx_orders_user_created ON orders (user_id, created_at DESC);",
		Explanation:  "нет индекса",
	}
	// Точное копирование эталона — очевидно успех.
	res := fallbackJudge(sc, sc.ReferenceFix)
	assert.True(t, res.IsSuccess, "эталонный фикс должен считаться успешным")
	assert.GreaterOrEqual(t, res.Score, 60)
	assert.NotEmpty(t, res.DetailedReview)
}

func TestFallbackJudge_GarbageFails(t *testing.T) {
	sc := &models.Scenario{
		Category:     "SQL",
		ReferenceFix: "CREATE INDEX idx_orders_user_created ON orders (user_id, created_at DESC);",
	}
	res := fallbackJudge(sc, "я не знаю что тут происходит, наверное перезапустить под")
	assert.False(t, res.IsSuccess)
	assert.Less(t, res.Score, 40)
}

func TestFallbackJudge_SecurityFixDetected(t *testing.T) {
	sc := &models.Scenario{
		Category:     "Security",
		ReferenceFix: `row := db.QueryRow("SELECT * FROM users WHERE id = $1", userID)`,
	}
	res := fallbackJudge(sc, `row := db.QueryRow("SELECT * FROM users WHERE id = $1", userID)`)
	assert.True(t, res.IsSuccess)
	assert.GreaterOrEqual(t, res.Score, 60)
}

// ────────────────────────────────────────────────────────────────
// extractMarkers — sanity check
// ────────────────────────────────────────────────────────────────

func TestExtractMarkers(t *testing.T) {
	m := extractMarkers("defer rows.Close() ... context.WithTimeout ... LIMIT 1")
	assert.Contains(t, m, "defer rows.close")
	assert.Contains(t, m, "context.withtimeout")
	assert.Contains(t, m, "limit 1")
}

// ────────────────────────────────────────────────────────────────
// Интеграционный мини-тест: ApplyDamage + HealthTick после неверной попытки
// ────────────────────────────────────────────────────────────────

func TestHealthSequence(t *testing.T) {
	h := InitialHealth
	// 3 подсказки
	for i := 0; i < 3; i++ {
		h = ApplyDamage(h, HintPenalty)
	}
	assert.Equal(t, 100-3*HintPenalty, h)

	// доп. логи
	h = ApplyDamage(h, ExtraLogsPenalty)
	assert.Equal(t, 100-3*HintPenalty-ExtraLogsPenalty, h)

	// неверная попытка
	h = ApplyDamage(h, WrongAttemptPenalty)
	assert.Equal(t, 100-3*HintPenalty-ExtraLogsPenalty-WrongAttemptPenalty, h)

	// успех — здоровье восстанавливается полностью
	h = InitialHealth
	assert.Equal(t, 100, h)
}
