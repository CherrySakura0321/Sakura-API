package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func lotteryError(c *gin.Context, err error) {
	var message *common.Message
	if errors.As(err, &message) {
		common.ApiError(c, message)
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		common.ApiErrorStatus(c, http.StatusNotFound, common.NewMessage("Draw record not found"))
		return
	}
	common.SysError(common.LogText("holiday lottery request failed: %v", err))
	common.ApiErrorT(c, "Couldn't complete this draw request. Try again")
}

func GetLottery(c *gin.Context) {
	preview, err := model.GetLotteryPreview(c.GetInt("id"), time.Now())
	if err != nil {
		lotteryError(c, err)
		return
	}
	common.ApiSuccess(c, preview)
}

func EnterLottery(c *gin.Context) {
	var req struct {
		Quote string `json:"quote"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Quote) != 64 {
		common.ApiErrorT(c, "Check the current prizes before drawing")
		return
	}
	result, err := model.DrawLottery(c.GetInt("id"), req.Quote, time.Now)
	if err != nil {
		lotteryError(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

func GetLotteryHistory(c *gin.Context) {
	getLotteryHistory(c, c.GetInt("id"), model.LotteryHistoryFilter{})
}

func AdminGetLotteryHistory(c *gin.Context) {
	day := c.DefaultQuery("day", model.LotteryDay(time.Now()))
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		common.ApiErrorT(c, "Choose a valid date")
		return
	}
	getLotteryHistory(c, 0, model.LotteryHistoryFilter{
		Day: day, User: strings.TrimSpace(c.Query("user")),
		Activity: strings.TrimSpace(c.Query("activity")), Prize: strings.TrimSpace(c.Query("prize")),
	})
}

func getLotteryHistory(c *gin.Context, userID int, filter model.LotteryHistoryFilter) {
	page := common.GetPageQuery(c)
	rows, total, stats, err := model.ListLotteryHistory(userID, filter, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		lotteryError(c, err)
		return
	}
	page.SetTotal(int(total))
	page.SetItems(rows)
	if userID != 0 {
		common.ApiSuccess(c, page)
		return
	}
	common.ApiSuccess(c, gin.H{"page": page, "stats": stats})
}

func RetryLottery(c *gin.Context) {
	retryLottery(c, c.GetInt("id"))
}

func AdminRetryLottery(c *gin.Context) {
	retryLottery(c, 0)
}

func retryLottery(c *gin.Context, owner int) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorStatus(c, http.StatusNotFound, common.NewMessage("Draw record not found"))
		return
	}
	result, err := model.RetryLotteryReward(id, owner)
	if err != nil {
		lotteryError(c, err)
		return
	}
	if owner == 0 {
		recordManageAuditFor(c, result.UserID, "lottery.retry", map[string]any{"draw_id": id, "sent": result.Status == "sent"})
	}
	common.ApiSuccess(c, result)
}

func AdminGetLottery(c *gin.Context) {
	settings, err := model.GetLotteryAdminSettings(c.GetInt("role") == common.RoleRootUser, time.Now())
	if err != nil {
		lotteryError(c, err)
		return
	}
	common.ApiSuccess(c, settings)
}

func AdminControlLottery(c *gin.Context) {
	var req model.LotteryControl
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Check the draw settings and try again")
		return
	}
	if err := model.ControlLottery(c.GetInt("id"), req, time.Now); err != nil {
		lotteryError(c, err)
		return
	}
	recordManageAudit(c, "lottery."+req.Action, map[string]any{"pool_id": req.PoolID, "until": req.Until, "version": req.Revision + 1})
	AdminGetLottery(c)
}

func RootSaveLottery(c *gin.Context) {
	var req struct {
		Revision int64               `json:"revision"`
		Config   model.LotteryConfig `json:"config"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Check the draw settings and try again")
		return
	}
	if err := model.SaveLotteryConfig(c.GetInt("id"), req.Revision, req.Config, time.Now); err != nil {
		lotteryError(c, err)
		return
	}
	recordManageAudit(c, "lottery.settings", map[string]any{"version": req.Revision + 1})
	AdminGetLottery(c)
}

func RootSetLotteryEnabled(c *gin.Context) {
	var req struct {
		Revision int64 `json:"revision"`
		Enabled  *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		common.ApiErrorT(c, "Check the draw settings and try again")
		return
	}
	if err := model.SetLotteryEnabled(c.GetInt("id"), req.Revision, *req.Enabled, time.Now); err != nil {
		lotteryError(c, err)
		return
	}
	action := "lottery.disable"
	if *req.Enabled {
		action = "lottery.enable"
	}
	recordManageAudit(c, action, map[string]any{"version": req.Revision + 1})
	AdminGetLottery(c)
}

func RootGetLotteryVersions(c *gin.Context) {
	page := common.GetPageQuery(c)
	rows, total, err := model.ListLotteryVersions(page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		lotteryError(c, err)
		return
	}
	page.SetTotal(int(total))
	page.SetItems(rows)
	common.ApiSuccess(c, page)
}
