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
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnnouncementRoutesIsolateAudienceAndPreserveLegacyPublicSettings(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(
		&model.UserSession{}, &model.UserAccessToken{}, &model.Announcement{}, &model.AnnouncementRecipient{}, &model.AuditLog{},
	))
	engine := gin.New()
	SetApiRouter(engine)

	member := func(name string, role int) (model.User, string) {
		t.Helper()
		user := model.User{Username: name, AffCode: name, Role: role, Group: "default", Status: common.UserStatusEnabled, AuthVersion: 1}
		require.NoError(t, model.DB.Create(&user).Error)
		session := &model.UserSession{
			SID: "announcement-fixture-" + name, UserID: user.Id, Version: 1, UserAuthVersion: 1,
			Status: model.UserSessionStatusActive, RefreshHash: "fixture-" + name, LoginMethod: "password",
			LastActiveAt: common.GetTimestamp(), ExpiresAt: common.GetTimestamp() + 3600,
		}
		require.NoError(t, model.CreateUserSession(session))
		token, _, err := service.IssueAccessToken(service.AuthIdentity{
			UserID: user.Id, SessionID: session.SID, UserAuthVersion: 1, SessionVersion: 1,
		})
		require.NoError(t, err)
		return user, token
	}
	admin, adminToken := member("announcement-admin", common.RoleAdminUser)
	target, targetToken := member("announcement-target", common.RoleCommonUser)
	_, otherToken := member("announcement-other", common.RoleCommonUser)

	request := func(method, path, token, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, req)
		return recorder
	}
	const adminPath = "/api/admin/announcements"
	const inboxPath = "/api/announcements"
	assert.Equal(t, http.StatusUnauthorized, request(http.MethodGet, inboxPath, "", "").Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, adminPath, targetToken, "").Code)

	const publicationKey = "0893f4b1-fdaf-48dc-8ec6-0803cc53e0b8"
	empty := request(http.MethodPost, adminPath, adminToken,
		fmt.Sprintf(`{"request_key":%q,"expected_count":3,"title":"Private title","body":"Private body","audience":"members","member_ids":[]}`, publicationKey))
	assert.Equal(t, http.StatusBadRequest, empty.Code)

	draft := fmt.Sprintf(`{"title":"Private title","body":"Private body","audience":"members","member_ids":[%d]}`, target.Id)
	preview := request(http.MethodPost, adminPath+"/preview", adminToken, draft)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	assert.Contains(t, preview.Body.String(), `"count":1`)

	publish := strings.TrimSuffix(draft, "}") + fmt.Sprintf(`,"request_key":%q,"expected_count":1}`, publicationKey)
	denied := request(http.MethodPost, adminPath, targetToken, publish)
	assert.Equal(t, http.StatusForbidden, denied.Code)
	initial := request(http.MethodPost, adminPath, adminToken, publish)
	require.Equal(t, http.StatusOK, initial.Code, initial.Body.String())
	repeated := request(http.MethodPost, adminPath, adminToken, publish)
	assert.JSONEq(t, initial.Body.String(), repeated.Body.String())
	changed := request(http.MethodPost, adminPath, adminToken, strings.Replace(publish, "Private body", "Edited body", 1))
	assert.Equal(t, http.StatusConflict, changed.Code)

	var created model.Announcement
	require.NoError(t, model.DB.Take(&created).Error)
	assert.Equal(t, admin.Id, created.ActorID)
	path := fmt.Sprintf("%s/%d/read", inboxPath, created.ID)
	assert.Equal(t, http.StatusNotFound, request(http.MethodPut, path, otherToken, "").Code)
	otherInbox := request(http.MethodGet, inboxPath, otherToken, "")
	require.Equal(t, http.StatusOK, otherInbox.Code, otherInbox.Body.String())
	assert.Contains(t, otherInbox.Body.String(), `"unread":0`)
	assert.NotContains(t, otherInbox.Body.String(), "Private")

	targetInbox := request(http.MethodGet, inboxPath, targetToken, "")
	require.Equal(t, http.StatusOK, targetInbox.Code, targetInbox.Body.String())
	assert.Contains(t, targetInbox.Header().Get("Cache-Control"), "no-store")
	assert.Contains(t, targetInbox.Body.String(), `"unread":1`)
	assert.Contains(t, targetInbox.Body.String(), "Private body")
	assert.NotContains(t, targetInbox.Body.String(), "actor_id")
	assert.Equal(t, http.StatusOK, request(http.MethodPut, path, targetToken, "").Code)
	assert.Equal(t, http.StatusOK, request(http.MethodPut, path, targetToken, "").Code)
	assert.Contains(t, request(http.MethodGet, inboxPath, targetToken, "").Body.String(), `"unread":0`)

	const older = `[{"id":1,"content":"Original public announcement","publishDate":"2026-12-01"}]`
	legacy := console_setting.GetConsoleSetting()
	saved := *legacy
	t.Cleanup(func() { *legacy = saved })
	legacy.Announcements, legacy.AnnouncementsEnabled = older, true
	status := request(http.MethodGet, "/api/status", "", "")
	assert.Contains(t, status.Body.String(), "Original public announcement")
	assert.NotContains(t, status.Body.String(), "Private")
	legacy.AnnouncementsEnabled = false
	assert.NotContains(t, request(http.MethodGet, "/api/status", "", "").Body.String(), "Original public announcement")
	assert.Contains(t, request(http.MethodGet, inboxPath, targetToken, "").Body.String(), "Private body")

	global := request(http.MethodPost, adminPath, adminToken,
		`{"request_key":"da8f1ba0-e5bb-4644-a1a1-157820e75b75","expected_count":3,"title":"Member bulletin","body":"All active members","audience":"all"}`)
	require.Equal(t, http.StatusOK, global.Code, global.Body.String())
	_, lateToken := member("announcement-late-signup", common.RoleCommonUser)
	assert.Contains(t, request(http.MethodGet, inboxPath, otherToken, "").Body.String(), "Member bulletin")
	assert.NotContains(t, request(http.MethodGet, inboxPath, lateToken, "").Body.String(), "Member bulletin")
	assert.Contains(t, request(http.MethodGet, adminPath, adminToken, "").Body.String(), "Private title")
}
