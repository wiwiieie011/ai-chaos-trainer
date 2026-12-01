package handler

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"ai-chaos-trainer/internal/models"
	"ai-chaos-trainer/internal/repository"
	"ai-chaos-trainer/internal/service"

	"github.com/gin-gonic/gin"
)

// API — хендлер-обёртка.
type API struct {
	sim *service.Simulator
	pg  *repository.Postgres
}

// NewAPI — конструктор.
func NewAPI(sim *service.Simulator, pg *repository.Postgres) *API {
	return &API{sim: sim, pg: pg}
}

// Register навешивает все роуты на gin.Engine.
func (a *API) Register(r *gin.Engine) {
	// Статика: web/ монтируется на /.
	r.Static("/assets", "./web")
	r.StaticFile("/", "./web/index.html")
	r.StaticFile("/index.html", "./web/index.html")
	r.StaticFile("/app.js", "./web/app.js")

	api := r.Group("/api")
	{
		api.GET("/scenarios", a.listScenarios)
		api.POST("/scenarios/generate", a.generateScenario)

		api.POST("/sessions/start", a.startSession)
		api.POST("/sessions/:id/logs", a.extraLogs)
		api.POST("/sessions/:id/hint", a.hint)
		api.POST("/sessions/:id/submit", a.submit)

		api.GET("/stats", a.stats)
		api.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	}
}

// ────────────────────────────────────────────────────────────────
// Handlers
// ────────────────────────────────────────────────────────────────

func (a *API) listScenarios(c *gin.Context) {
	list, err := a.pg.ListScenarios()
	if err != nil {
		fail(c, http.StatusInternalServerError, "не удалось получить сценарии")
		return
	}
	items := make([]models.ScenarioListItem, 0, len(list))
	for _, s := range list {
		items = append(items, models.ScenarioListItem{
			ID: s.ID, Title: s.Title, Category: s.Category,
			Difficulty: s.Difficulty, Description: s.Description,
			IsGenerated: s.IsGenerated,
		})
	}
	c.JSON(http.StatusOK, gin.H{"scenarios": items})
}

func (a *API) generateScenario(c *gin.Context) {
	var req models.GenerateScenarioRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "некорректный запрос: "+err.Error())
		return
	}
	sc, err := a.sim.GenerateScenario(c.Request.Context(), req.Topic, req.Difficulty)
	if err != nil {
		log.Printf("scenario generation failed: %v", err)
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"scenario": sc})
}

func (a *API) startSession(c *gin.Context) {
	var req models.StartSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "некорректный запрос: "+err.Error())
		return
	}
	resp, err := a.sim.StartSession(c.Request.Context(), req.ScenarioID, req.UserName)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (a *API) extraLogs(c *gin.Context) {
	id := c.Param("id")
	resp, err := a.sim.RequestExtraLogs(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusNotFound, err.Error())
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (a *API) hint(c *gin.Context) {
	id := c.Param("id")
	var req models.HintRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "некорректный запрос: "+err.Error())
		return
	}
	resp, err := a.sim.AskMentor(c.Request.Context(), id, req)
	if err != nil {
		fail(c, http.StatusNotFound, err.Error())
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (a *API) submit(c *gin.Context) {
	id := c.Param("id")
	var req models.SubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "некорректный запрос: "+err.Error())
		return
	}
	if err := service.ValidateSolution(req.Solution); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := a.sim.Submit(c.Request.Context(), id, req.Solution)
	if err != nil {
		fail(c, http.StatusNotFound, err.Error())
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (a *API) stats(c *gin.Context) {
	user := strings.TrimSpace(c.Query("user"))
	if user == "" {
		fail(c, http.StatusBadRequest, "параметр 'user' обязателен")
		return
	}
	resp, err := a.sim.GetStats(user)
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, resp)
}

// fail — единый формат ошибки.
func fail(c *gin.Context, code int, msg string) {
	c.AbortWithStatusJSON(code, gin.H{"error": msg})
}

// классификация ошибок для отладки (не используется в коде, но оставлено как API)
var _ = errors.New
