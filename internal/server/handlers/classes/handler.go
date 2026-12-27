package classes

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const basePath = "/classes"

type classStore interface {
	Create(ctx context.Context, treasurerID int64, c model.Class) (*model.Class, error)
	ListForUser(ctx context.Context, userID int64) ([]model.Class, error)
	GetForUser(ctx context.Context, id, userID int64) (*model.Class, error)
	RegenerateAccessCode(ctx context.Context, id int64) (*model.Class, error)
	Join(ctx context.Context, childID, requestedByID int64, accessCode string) (*model.ClassMembership, error)
	ListJoinRequests(ctx context.Context, classID int64) ([]model.ClassMembership, error)
	ApproveJoinRequest(ctx context.Context, classID, childID int64) error
	RejectJoinRequest(ctx context.Context, classID, childID int64) error
	ListChildren(ctx context.Context, classID int64) ([]model.ClassMembership, error)
	RemoveChild(ctx context.Context, classID, childID int64) error
}

type childStore interface {
	GetForParent(ctx context.Context, id, parentID int64) (*model.Child, error)
}

type Handler struct {
	classes  classStore
	children childStore
	store    storage.Storage
}

func NewHandler(classes classStore, children childStore, store storage.Storage) *Handler {
	return &Handler{classes: classes, children: children, store: store}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath)
	g.GET("", h.List)
	g.POST("", h.Create)
	g.POST("/join", h.Join)
	g.GET("/:id", h.Get)
	g.POST("/:id/access-code", h.RegenerateAccessCode)
	g.GET("/:id/join-requests", h.ListJoinRequests)
	g.POST("/:id/join-requests/:childId/approve", h.ApproveJoinRequest)
	g.DELETE("/:id/join-requests/:childId", h.RejectJoinRequest)
	g.GET("/:id/children", h.ListChildren)
	g.DELETE("/:id/children/:childId", h.RemoveChild)
}

func (h *Handler) Create(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req CreateClassRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	newClass, err := req.toClass()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	created, err := h.classes.Create(ctx.Request.Context(), userID, newClass)
	if err != nil {
		handlers.InternalError(ctx, "create class", err)
		return
	}

	ctx.JSON(http.StatusCreated, NewClassResponse(created, userID, h.store))
}

func (h *Handler) List(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	list, err := h.classes.ListForUser(ctx.Request.Context(), userID)
	if err != nil {
		handlers.InternalError(ctx, "list classes", err)
		return
	}

	resp := make([]ClassResponse, 0, len(list))
	for i := range list {
		resp = append(resp, NewClassResponse(&list[i], userID, h.store))
	}
	ctx.JSON(http.StatusOK, resp)
}

func (h *Handler) Get(ctx *gin.Context) {
	c, userID, ok := h.classOfCurrentUser(ctx)
	if !ok {
		return
	}

	ctx.JSON(http.StatusOK, NewClassResponse(c, userID, h.store))
}

func (h *Handler) RegenerateAccessCode(ctx *gin.Context) {
	c, userID, ok := h.unblockedClassOfTreasurer(ctx)
	if !ok {
		return
	}

	updated, err := h.classes.RegenerateAccessCode(ctx.Request.Context(), c.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		classNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "regenerate access code", err)
		return
	}
	c.AccessCode, c.AccessCodeGeneratedAt = updated.AccessCode, updated.AccessCodeGeneratedAt

	ctx.JSON(http.StatusOK, NewClassResponse(c, userID, h.store))
}

func (h *Handler) Join(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req JoinClassRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	child, err := h.children.GetForParent(ctx.Request.Context(), req.ChildID, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		childNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get child", err)
		return
	}

	membership, err := h.classes.Join(ctx.Request.Context(), child.ID, userID, util.NormalizeAccessCode(req.AccessCode))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "no class has this access code")
		return
	}
	if errors.Is(err, class.ErrBlocked) {
		handlers.Error(ctx, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		handlers.Error(ctx, http.StatusConflict, "child already belongs to a class or waits for approval")
		return
	}
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		childNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "join class", err)
		return
	}

	ctx.JSON(http.StatusCreated, NewJoinedClassResponse(membership))
}

func (h *Handler) ListJoinRequests(ctx *gin.Context) {
	c, _, ok := h.classOfTreasurer(ctx)
	if !ok {
		return
	}

	list, err := h.classes.ListJoinRequests(ctx.Request.Context(), c.ID)
	if err != nil {
		handlers.InternalError(ctx, "list join requests", err)
		return
	}

	resp := make([]JoinRequestResponse, 0, len(list))
	for i := range list {
		resp = append(resp, NewJoinRequestResponse(&list[i], h.store))
	}
	ctx.JSON(http.StatusOK, resp)
}

func (h *Handler) ApproveJoinRequest(ctx *gin.Context) {
	h.decideJoinRequest(ctx, "approve join request", h.classes.ApproveJoinRequest)
}

func (h *Handler) RejectJoinRequest(ctx *gin.Context) {
	h.decideJoinRequest(ctx, "reject join request", h.classes.RejectJoinRequest)
}

func (h *Handler) decideJoinRequest(ctx *gin.Context, action string, decide func(ctx context.Context, classID, childID int64) error) {
	c, _, ok := h.unblockedClassOfTreasurer(ctx)
	if !ok {
		return
	}

	childID, err := strconv.ParseInt(ctx.Param("childId"), 10, 64)
	if err != nil {
		joinRequestNotFound(ctx)
		return
	}

	err = decide(ctx.Request.Context(), c.ID, childID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		joinRequestNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, action, err)
		return
	}

	ctx.Status(http.StatusNoContent)
}

func (h *Handler) ListChildren(ctx *gin.Context) {
	c, _, ok := h.classOfCurrentUser(ctx)
	if !ok {
		return
	}

	list, err := h.classes.ListChildren(ctx.Request.Context(), c.ID)
	if err != nil {
		handlers.InternalError(ctx, "list children of class", err)
		return
	}

	resp := make([]ClassChildResponse, 0, len(list))
	for i := range list {
		resp = append(resp, NewClassChildResponse(&list[i], h.store))
	}
	ctx.JSON(http.StatusOK, resp)
}

func (h *Handler) RemoveChild(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	classID, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		classNotFound(ctx)
		return
	}
	childID, err := strconv.ParseInt(ctx.Param("childId"), 10, 64)
	if err != nil {
		childNotFound(ctx)
		return
	}

	_, err = h.children.GetForParent(ctx.Request.Context(), childID, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if _, _, ok := h.classOfTreasurer(ctx); !ok {
			return
		}
	} else if err != nil {
		handlers.InternalError(ctx, "get child", err)
		return
	}

	err = h.classes.RemoveChild(ctx.Request.Context(), classID, childID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		childNotFound(ctx)
		return
	}
	if errors.Is(err, class.ErrBlocked) {
		handlers.Error(ctx, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "remove child from class", err)
		return
	}

	ctx.Status(http.StatusNoContent)
}

func (h *Handler) classOfTreasurer(ctx *gin.Context) (*model.Class, int64, bool) {
	c, userID, ok := h.classOfCurrentUser(ctx)
	if !ok {
		return nil, 0, false
	}
	if c.TreasurerID != userID {
		handlers.Error(ctx, http.StatusForbidden, "only the treasurer can do this")
		return nil, 0, false
	}
	return c, userID, true
}

func (h *Handler) unblockedClassOfTreasurer(ctx *gin.Context) (*model.Class, int64, bool) {
	c, userID, ok := h.classOfTreasurer(ctx)
	if !ok {
		return nil, 0, false
	}
	if c.IsBlocked {
		handlers.Error(ctx, http.StatusConflict, class.ErrBlocked.Error())
		return nil, 0, false
	}
	return c, userID, true
}

func (h *Handler) classOfCurrentUser(ctx *gin.Context) (*model.Class, int64, bool) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return nil, 0, false
	}

	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		classNotFound(ctx)
		return nil, 0, false
	}

	c, err := h.classes.GetForUser(ctx.Request.Context(), id, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		classNotFound(ctx)
		return nil, 0, false
	}
	if err != nil {
		handlers.InternalError(ctx, "get class", err)
		return nil, 0, false
	}
	return c, userID, true
}

func classNotFound(ctx *gin.Context) {
	handlers.Error(ctx, http.StatusNotFound, "class not found")
}

func childNotFound(ctx *gin.Context) {
	handlers.Error(ctx, http.StatusNotFound, "child not found")
}

func joinRequestNotFound(ctx *gin.Context) {
	handlers.Error(ctx, http.StatusNotFound, "join request not found")
}
