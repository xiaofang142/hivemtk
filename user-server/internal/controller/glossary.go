package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/errhttp"
	i18npkg "hivemtk-user/internal/pkg/i18n"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service/translation"
)

type GlossaryController struct {
	svc       *translation.GlossaryService
	validator *translation.PostValidator
}

func NewGlossaryController(svc *translation.GlossaryService) *GlossaryController {
	return &GlossaryController{
		svc:       svc,
		validator: translation.NewPostValidator(),
	}
}

func (ctrl *GlossaryController) RegisterRoutes(router *gin.RouterGroup) {
	g := router.Group("/glossaries")
	{
		g.POST("", ctrl.Create)
		g.GET("", ctrl.List)
		g.GET("/:term_id", ctrl.Get)
		g.PUT("/:term_id", ctrl.Update)
		g.DELETE("/:term_id", ctrl.Delete)
		g.POST("/validate", ctrl.Validate)
	}
}

// @Summary      创建术语表词条
// @Tags      glossary
// @Router    /api/glossaries [post]
func (ctrl *GlossaryController) Create(c *gin.Context) {
	var req dto.GlossaryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：term_id、category、translations（多语言译法）均为必填；preserve / pattern / status 可选")
		return
	}
	g := translation.ToGlossaryModel(&req)
	if err := ctrl.svc.Create(c.Request.Context(), g); err != nil {
		var dup *translation.GlossaryDuplicateError
		if errors.As(err, &dup) {
			response.Error(c, http.StatusConflict, dup.Error())
			return
		}
		response.ErrorFromDB(c, err, "创建术语失败")
		return
	}
	response.Success(c, translation.FromGlossaryModel(g), "创建成功")
}

// @Summary      列表查询（支持 category/status/keyword 过滤 + 分页）
// @Tags      glossary
// @Router    /api/glossaries [get]
func (ctrl *GlossaryController) List(c *gin.Context) {
	var req dto.GlossaryListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：查询条件不合法（page / page_size 需为数字）")
		return
	}
	if req.Page < 1 {
		req.Page = 1
	}
	if req.PageSize < 1 || req.PageSize > 100 {
		req.PageSize = 20
	}

	list, total, err := ctrl.svc.List(c.Request.Context(), req)
	if err != nil {
		response.ErrorFromDB(c, err, "获取术语失败")
		return
	}
	response.SuccessWithPage(c, translation.FromGlossaryModelList(list), int64(req.Page), int64(req.PageSize), total)
}

// @Summary      按词条 ID 查询术语
// @Tags      glossary
// @Router    /api/glossaries/{term_id} [get]
func (ctrl *GlossaryController) Get(c *gin.Context) {
	termID := c.Param("term_id")
	if termID == "" {
		response.Error(c, http.StatusBadRequest, "term_id 不能为空")
		return
	}
	g, err := ctrl.svc.GetByTermID(c.Request.Context(), termID)
	if err != nil {
		if errors.Is(err, translation.ErrGlossaryNotFound) {
			response.NotFoundError(c, "术语")
			return
		}
		response.ErrorFromDB(c, err, "获取术语失败")
		return
	}
	response.Success(c, translation.FromGlossaryModel(g), "获取成功")
}

// @Summary      更新术语表词条
// @Tags      glossary
// @Router    /api/glossaries/{term_id} [put]
func (ctrl *GlossaryController) Update(c *gin.Context) {
	termID := c.Param("term_id")
	if termID == "" {
		response.Error(c, http.StatusBadRequest, "term_id 不能为空")
		return
	}
	existing, err := ctrl.svc.GetByTermID(c.Request.Context(), termID)
	if err != nil {
		if errors.Is(err, translation.ErrGlossaryNotFound) {
			response.NotFoundError(c, "术语")
			return
		}
		response.ErrorFromDB(c, err, "获取术语失败")
		return
	}

	var req dto.GlossaryUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：term_id、category、translations（多语言译法）均为必填；preserve / pattern / status 可选")
		return
	}
	updated := translation.ToGlossaryModelUpdate(&req)
	updated.ID = existing.ID
	updated.TermID = termID
	if updated.Status == "" {
		updated.Status = existing.Status
	}
	if err := ctrl.svc.Update(c.Request.Context(), updated); err != nil {
		response.ErrorFromDB(c, err, "更新术语失败")
		return
	}
	if fresh, ferr := ctrl.svc.GetByTermID(c.Request.Context(), termID); ferr == nil && fresh != nil {
		response.Success(c, translation.FromGlossaryModel(fresh), "更新成功")
		return
	}
	response.Success(c, translation.FromGlossaryModel(updated), "更新成功")
}

// @Summary      删除术语表词条
// @Tags      glossary
// @Router    /api/glossaries/{term_id} [delete]
func (ctrl *GlossaryController) Delete(c *gin.Context) {
	termID := c.Param("term_id")
	if termID == "" {
		response.Error(c, http.StatusBadRequest, "term_id 不能为空")
		return
	}
	if err := ctrl.svc.Delete(c.Request.Context(), termID); err != nil {
		if errors.Is(err, translation.ErrGlossaryNotFound) || errhttp.IsNotFoundError(err) {
			response.NotFound(c, "术语不存在")
			return
		}
		response.ErrorFromDB(c, err, "删除术语失败")
		return
	}
	response.Success(c, nil, "删除成功")
}

// @Summary 预览某段文本的术语校验结果
// @Tags      glossary
// @Router    /api/glossaries/validate [post]
func (ctrl *GlossaryController) Validate(c *gin.Context) {
	var req dto.GlossaryValidateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：term_id、category、translations（多语言译法）均为必填；preserve / pattern / status 可选")
		return
	}
	lang := i18npkg.NormalizeLang(req.Lang)
	view, err := ctrl.svc.LoadByLang(c.Request.Context(), lang)
	if err != nil {
		response.ErrorFromDB(c, err, "加载术语表失败")
		return
	}
	corrected, issues := ctrl.validator.Validate(req.Text, lang, view)
	resp := &dto.GlossaryValidateResponse{
		OriginalText:  req.Text,
		CorrectedText: corrected,
		Issues:        make([]dto.GlossaryValidateIssue, 0, len(issues)),
	}
	for _, iss := range issues {
		resp.Issues = append(resp.Issues, dto.GlossaryValidateIssue{
			Type:     iss.Type,
			Term:     iss.Term,
			Expected: iss.Expected,
			Actual:   iss.Actual,
		})
	}
	response.Success(c, resp, "校验完成")
}
