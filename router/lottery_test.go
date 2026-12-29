package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLotteryRoutes(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Option{}, &model.UserSession{}, &model.UserAccessToken{}, &model.LotteryDraw{}, &model.LotteryState{}, &model.LotteryVersion{}, &model.AuditLog{}))
	engine := gin.New()
	SetApiRouter(engine)
	login := func(name string, role int) (int, string) {
		t.Helper()
		user := model.User{Username: name, AffCode: name, Role: role, Status: common.UserStatusEnabled, AuthVersion: 1}
		require.NoError(t, model.DB.Create(&user).Error)
		session := &model.UserSession{SID: name, UserID: user.Id, Version: 1, UserAuthVersion: 1,
			Status: model.UserSessionStatusActive, RefreshHash: name, LoginMethod: "password", ExpiresAt: common.GetTimestamp() + 3600}
		require.NoError(t, model.CreateUserSession(session))
		token, _, err := service.IssueAccessToken(service.AuthIdentity{UserID: user.Id, SessionID: session.SID, UserAuthVersion: 1, SessionVersion: 1})
		require.NoError(t, err)
		return user.Id, token
	}
	owner, member := login("draw-owner", common.RoleCommonUser)
	_, other := login("draw-other", common.RoleCommonUser)
	_, admin := login("draw-admin", common.RoleAdminUser)
	_, root := login("draw-root", common.RoleRootUser)
	row := model.LotteryDraw{UserID: owner, Username: "draw-owner", Day: "2000-01-01", PrizeName: "Private prize", Status: "sent", Kind: "none", Offers: "[]"}
	require.NoError(t, model.DB.Create(&row).Error)
	request := func(method, path, token string, body ...string) *httptest.ResponseRecorder {
		t.Helper()
		payload := `{"revision":0,"action":"pause","enabled":true}`
		if len(body) != 0 {
			payload = body[0]
		}
		req := httptest.NewRequest(method, path, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, req)
		return recorder
	}
	const userPath, adminPath = "/api/lottery/history", "/api/admin/lottery"
	assert.Equal(t, http.StatusUnauthorized, request(http.MethodGet, userPath, "").Code)
	assert.Contains(t, request(http.MethodGet, userPath, member).Body.String(), "Private prize")
	assert.NotContains(t, request(http.MethodGet, userPath+"?user_id="+fmt.Sprint(owner), other).Body.String(), "Private prize")
	assert.Equal(t, http.StatusNotFound, request(http.MethodPost, fmt.Sprintf("%s/%d/retry", userPath, row.ID), other).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodPost, adminPath+"/control", member).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodPut, adminPath+"/settings", admin).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodPut, adminPath+"/enabled", admin).Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, adminPath+"/versions", admin).Code)
	assert.Contains(t, request(http.MethodPost, adminPath+"/control", admin).Body.String(), `"success":true`)
	assert.Equal(t, http.StatusOK, request(http.MethodGet, adminPath+"/versions", root).Code)
	assert.Contains(t, request(http.MethodGet, adminPath+"/history?day=2000-01-01", admin).Body.String(), "Private prize")

	const cfg = `{"revision":1,"config":{"default_pool":"pool","pools":[{"id":"pool","name":"Pool","prizes":[{"id":"balance","name":"Balance","kind":"balance","weight":1000000,"quota":15}]}]}}`
	require.Contains(t, request(http.MethodPut, adminPath+"/settings", root, cfg).Body.String(), `"success":true`)
	require.Contains(t, request(http.MethodPut, adminPath+"/enabled", root, `{"revision":2,"enabled":true}`).Body.String(), `"success":true`)
	require.Contains(t, request(http.MethodPost, adminPath+"/control", admin, `{"revision":3,"action":"open","pool_id":"pool"}`).Body.String(), `"success":true`)
	rr := request(http.MethodGet, "/api/lottery", member)
	assert.Contains(t, rr.Header().Get("Cache-Control"), "no-store")
	var preview struct {
		Success bool
		Data    model.LotteryPreview
	}
	require.NoError(t, common.Unmarshal(rr.Body.Bytes(), &preview))
	require.True(t, preview.Success && preview.Data.CanDraw, rr.Body.String())
	payload := fmt.Sprintf(`{"quote":%q}`, preview.Data.Quote)
	first := request(http.MethodPost, "/api/lottery/draw", member, payload)
	require.Contains(t, first.Body.String(), `"status":"sent"`)
	second := request(http.MethodPost, "/api/lottery/draw", member, payload)
	assert.JSONEq(t, first.Body.String(), second.Body.String())
	var user model.User
	require.NoError(t, model.DB.First(&user, owner).Error)
	assert.Equal(t, 15, user.Quota)
}
