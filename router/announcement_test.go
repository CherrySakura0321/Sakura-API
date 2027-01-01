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
	receipts := fmt.Sprintf("%s/%d/recipients", adminPath, created.ID)
	assert.Equal(t, http.StatusUnauthorized, request(http.MethodGet, receipts, "", "").Code)
	assert.Equal(t, http.StatusForbidden, request(http.MethodGet, receipts, targetToken, "").Code)
	assert.Equal(t, http.StatusBadRequest, request(http.MethodGet, receipts+"?state=bogus", adminToken, "").Code)
	assert.Equal(t, http.StatusBadRequest, request(http.MethodGet, receipts+"?before=-1", adminToken, "").Code)
	assert.Equal(t, http.StatusNotFound, request(http.MethodGet, adminPath+"/99999/recipients", adminToken, "").Code)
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

	list := func(url string) ([]model.AnnouncementReceipt, int) {
		t.Helper()
		res := request(http.MethodGet, url, adminToken, "")
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		assert.Contains(t, res.Header().Get("Cache-Control"), "no-store")
		for _, key := range []string{"email", "password", "setting", "access_token", "aff_code"} {
			assert.NotContains(t, res.Body.String(), fmt.Sprintf("%q:", key))
		}
		var page struct {
			Data struct {
				Items []model.AnnouncementReceipt
				Next  int
			}
		}
		require.NoError(t, common.Unmarshal(res.Body.Bytes(), &page))
		return page.Data.Items, page.Data.Next
	}
	personal, _ := list(receipts)
	require.Len(t, personal, 1)
	require.NotNil(t, personal[0].Member)
	assert.Equal(t, target.Username, personal[0].Member.Username)
	assert.True(t, personal[0].Read)
	assert.Equal(t, model.DeliveryInApp, personal[0].State)
	var broadcast model.Announcement
	require.NoError(t, model.DB.Where("audience = ?", model.AnnouncementAll).Take(&broadcast).Error)
	url := fmt.Sprintf("%s/%d/recipients", adminPath, broadcast.ID)
	noReceipts, _ := list(url)
	assert.Empty(t, noReceipts)
	// A separate completed external broadcast has both historical receipts and deleted accounts.
	broadcast = model.Announcement{RequestKey: "receipt-pages", Kind: model.AnnouncementManual, Audience: model.AnnouncementAll, External: true, Expanded: true, AudienceCount: 23, MaxUserID: 23}
	require.NoError(t, model.DB.Create(&broadcast).Error)
	url = fmt.Sprintf("%s/%d/recipients", adminPath, broadcast.ID)
	rows := make([]model.AnnouncementRecipient, 0, 23)
	for id := 1; id <= 23; id++ {
		r := broadcast.Recipient(id)
		r.State = model.DeliverySent
		if id == 6 {
			r.State = model.DeliverySkipped
			r.Reason = "no_email_address"
		}
		if id == 7 {
			r.State = model.DeliverySending
		}
		if id == 8 {
			r.State = model.DeliveryPending
		}
		rows = append(rows, r)
	}
	require.NoError(t, model.DB.Create(&rows).Error)
	page, next := list(url)
	require.Len(t, page, 20)
	assert.Nil(t, page[0].Member)
	assert.Equal(t, 23, page[0].UserID)
	assert.Empty(t, page[0].Channel)
	assert.Equal(t, 4, next)
	rest, last := list(url + "?before=4")
	assert.Len(t, rest, 3)
	assert.Zero(t, last)
	pending, _ := list(url + "?state=pending")
	assert.Len(t, pending, 2)
	skipped, _ := list(url + "?state=skipped")
	require.Len(t, skipped, 1)
	assert.Equal(t, "no_email_address", skipped[0].Reason)
	require.NoError(t, model.DB.Delete(&target).Error)
	deleted, _ := list(receipts)
	require.Len(t, deleted, 1)
	assert.Nil(t, deleted[0].Member)
	assert.Equal(t, target.Id, deleted[0].UserID)
	assert.Contains(t, request(http.MethodGet, adminPath, adminToken, "").Body.String(), admin.Username)
}
