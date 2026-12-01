package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ai-chaos-trainer/internal/models"

	"github.com/stretchr/testify/require"
)

func TestValidateGeneratedScenario(t *testing.T) {
	scenario := &models.Scenario{
		Title:            "HTTP client ignores request deadline",
		Category:         "Backend",
		Difficulty:       "Middle",
		Description:      "Requests stall and upstream workers accumulate.",
		BrokenCode:       "func call(ctx context.Context) {\n client.Get(url)\n}",
		InitialLogs:      models.LogLines{"1", "2", "3", "4", "5"},
		HiddenLogs:       models.LogLines{"deadline was not propagated"},
		ReferenceFix:     "Use a request bound to ctx.",
		Explanation:      "The request has no deadline.",
		InitialMetrics:   models.ScenarioMetrics{CPU: 85, Latency: 1800, NormalCPU: 30, NormalLatency: 120},
		SolutionCriteria: []string{"The outbound request honors the caller context."},
		InitialGreeting:  "The latency rises while worker count grows. What deadline reaches the HTTP request?",
	}

	require.NoError(t, validateGeneratedScenario(scenario, "Middle"))
	require.ErrorContains(t, validateGeneratedScenario(scenario, "Junior"), "difficulty")

	scenario.InitialLogs = scenario.InitialLogs[:4]
	require.ErrorContains(t, validateGeneratedScenario(scenario, "Middle"), "initial_logs")
}

func TestHasScenarioTitleNormalizesWhitespaceAndCase(t *testing.T) {
	require.True(t, hasScenarioTitle([]string{"  Pool   exhaustion  "}, "pool exhaustion"))
	require.False(t, hasScenarioTitle([]string{"Pool exhaustion"}, "Connection race"))
}

func TestStripCodeFence(t *testing.T) {
	got := stripCodeFence("```json\n{\"title\":\"incident\"}\n```")
	require.Equal(t, `{"title":"incident"}`, got)
}

func TestGenerateScenarioRequiresKotanAPIKey(t *testing.T) {
	service := &LLMService{}
	_, err := service.GenerateScenario(context.Background(), "backend", "Junior", nil)
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "KOTAN_API_KEY"))
}

func TestKotanChatRequestSetsOutputTokenLimit(t *testing.T) {
	request := chatRequest{
		Model:     "kotan-fast",
		Messages:  []chatMessage{{Role: "user", Content: "generate an incident"}},
		MaxTokens: 2048,
	}
	body, err := json.Marshal(request)
	require.NoError(t, err)
	require.Contains(t, string(body), `"max_tokens":2048`)
	require.NotContains(t, string(body), `"response_format"`)
}
