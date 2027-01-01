package controller

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const announcementPageSize = 20

type announcementDraft struct {
	Title     string `json:"title"`
	Body      string `json:"body"`
	Audience  string `json:"audience"`
	MemberIDs []int  `json:"member_ids"`
	External  bool   `json:"external"`
}

type announcementPublishRequest struct {
	announcementDraft
	RequestKey    string `json:"request_key"`
	ExpectedCount int64  `json:"expected_count"`
}

func (draft *announcementDraft) normalize() error {
	draft.Title = strings.TrimSpace(draft.Title)
	draft.Body = strings.TrimSpace(strings.ReplaceAll(draft.Body, "\r\n", "\n"))
	if draft.Title == "" || utf8.RuneCountInString(draft.Title) > 120 ||
		strings.ContainsFunc(draft.Title, unicode.IsControl) {
		return common.NewMessage("Enter a title of up to 120 characters")
	}
	if draft.Body == "" || utf8.RuneCountInString(draft.Body) > 4000 ||
		strings.ContainsFunc(draft.Body, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return common.NewMessage("Enter a message of up to 4,000 characters")
	}
	if len(draft.MemberIDs) > 100 || slices.ContainsFunc(draft.MemberIDs, func(id int) bool { return id <= 0 }) {
		return common.NewMessage("Select up to 100 active members")
	}
	slices.Sort(draft.MemberIDs)
	draft.MemberIDs = slices.Compact(draft.MemberIDs)
	if draft.Audience == model.AnnouncementMembers && len(draft.MemberIDs) == 0 {
		return common.NewMessage("Select at least one member")
	}
	if draft.Audience != model.AnnouncementMembers && (draft.Audience != model.AnnouncementAll || len(draft.MemberIDs) != 0) {
		return common.NewMessage("Choose who can see the announcement")
	}
	return nil
}

func announcementError(c *gin.Context, err error, failure *common.Message) {
	switch {
	case errors.Is(err, model.ErrAnnouncementNoRecipients):
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("No one can receive this announcement"))
	case errors.Is(err, model.ErrAnnouncementAudience):
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Some selected accounts are unavailable. Choose the members again."))
	case errors.Is(err, model.ErrAnnouncementSnapshotChanged):
		common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("The number of recipients changed. Preview the announcement again."))
	case errors.Is(err, model.ErrAnnouncementConflict):
		common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("This preview was already used. Preview the announcement again."))
	case errors.Is(err, gorm.ErrRecordNotFound):
		common.ApiErrorStatus(c, http.StatusNotFound, common.NewMessage("Announcement not found"))
	default:
		common.ApiErrorStatus(c, http.StatusInternalServerError, failure)
	}
}

func bindAnnouncementDraft(c *gin.Context, request any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32*1024)
	if err := common.DecodeJsonBody(c.Request.Body, request); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Check the announcement and try again"))
		return false
	}
	return true
}

func PreviewAnnouncement(c *gin.Context) {
	var draft announcementDraft
	if !bindAnnouncementDraft(c, &draft) {
		return
	}
	if err := draft.normalize(); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	size, err := model.MeasureAnnouncementAudience(model.AnnouncementDB(c.Request.Context()), draft.Audience, draft.MemberIDs)
	if err != nil {
		announcementError(c, err, common.NewMessage("Could not check the recipients. Try again."))
		return
	}
	common.ApiSuccess(c, size)
}

func PublishAnnouncement(c *gin.Context) {
	var request announcementPublishRequest
	if !bindAnnouncementDraft(c, &request) {
		return
	}
	if err := request.normalize(); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	key, err := uuid.Parse(request.RequestKey)
	if err != nil || key == uuid.Nil || request.ExpectedCount <= 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Preview the announcement again"))
		return
	}
	encoded, err := common.Marshal(request.announcementDraft)
	if err != nil {
		announcementError(c, err, common.NewMessage("Could not publish the announcement. Try again."))
		return
	}
	actor := c.GetInt("id")
	publication, err := model.CreateManualAnnouncement(c.Request.Context(), model.Announcement{
		RequestKey:    model.AnnouncementRequestKey(actor, key.String()),
		RequestDigest: fmt.Sprintf("%x", sha256.Sum256(encoded)), Kind: model.AnnouncementManual,
		Audience: request.Audience, Title: request.Title, Body: request.Body, External: request.External, ActorID: actor,
	}, request.MemberIDs, request.ExpectedCount)
	if err != nil {
		announcementError(c, err, common.NewMessage("Could not publish the announcement. Try again."))
		return
	}
	if publication.External || !publication.Expanded {
		service.WakeAnnouncementDelivery()
	}
	common.ApiSuccess(c, gin.H{"id": publication.ID, "audience_count": publication.AudienceCount})
}

type announcementInboxItem struct {
	ID         int64                           `json:"id"`
	Kind       string                          `json:"kind"`
	Title      string                          `json:"title,omitempty"`
	Body       string                          `json:"body,omitempty"`
	RouteGroup string                          `json:"route_group,omitempty"`
	Changes    []model.AnnouncementModelChange `json:"changes,omitempty"`
	ReadAt     int64                           `json:"read_at"`
	CreatedAt  int64                           `json:"created_at"`
}

func announcementChanges(publication model.Announcement) ([]model.AnnouncementModelChange, error) {
	var changes []model.AnnouncementModelChange
	if publication.Changes != "" {
		if err := common.UnmarshalJsonStr(string(publication.Changes), &changes); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

func announcementCursor(c *gin.Context) (int64, bool) {
	cursor, err := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
	if err != nil || cursor < 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Refresh the page to see announcements"))
		return 0, false
	}
	return cursor, true
}

func currentAnnouncementUser(c *gin.Context) (model.User, bool) {
	user, err := model.AnnouncementUser(c.Request.Context(), c.GetInt("id"))
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && user.Status != common.UserStatusEnabled {
		common.ApiErrorStatus(c, http.StatusUnauthorized, common.NewMessage("Sign in with an enabled account to see announcements"))
		return model.User{}, false
	}
	if err != nil {
		announcementError(c, err, common.NewMessage("Could not load announcements. Try again."))
		return model.User{}, false
	}
	return user, true
}

func GetAnnouncementInbox(c *gin.Context) {
	cursor, ok := announcementCursor(c)
	if !ok {
		return
	}
	user, ok := currentAnnouncementUser(c)
	if !ok {
		return
	}
	guards := service.AnnouncementInboxAccess(user)
	rows, unread, err := model.ListAnnouncementInbox(c.Request.Context(), user.Id, guards, cursor, announcementPageSize+1)
	if err != nil {
		announcementError(c, err, common.NewMessage("Could not load announcements. Try again."))
		return
	}
	var next int64
	if len(rows) > announcementPageSize {
		rows = rows[:announcementPageSize]
		next = rows[len(rows)-1].ID
	}
	items := make([]announcementInboxItem, 0, len(rows))
	for _, row := range rows {
		changes, err := announcementChanges(row.Announcement)
		if err != nil {
			announcementError(c, err, common.NewMessage("Could not load announcements. Try again."))
			return
		}
		items = append(items, announcementInboxItem{
			ID: row.ID, Kind: row.Kind, Title: row.Title, Body: row.Body, RouteGroup: row.RouteGroup,
			Changes: changes, ReadAt: row.ReadAt, CreatedAt: row.CreatedAt,
		})
	}
	common.ApiSuccess(c, gin.H{"items": items, "unread": unread, "next": next})
}

func ReadAnnouncement(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Announcement not found"))
		return
	}
	user, ok := currentAnnouncementUser(c)
	if !ok {
		return
	}
	guards := service.AnnouncementInboxAccess(user)
	if err := model.MarkAnnouncementRead(c.Request.Context(), user.Id, id, guards); err != nil {
		announcementError(c, err, common.NewMessage("Could not mark the announcement as read. Try again."))
		return
	}
	common.ApiSuccess(c, nil)
}

func GetAnnouncementHistory(c *gin.Context) {
	cursor, ok := announcementCursor(c)
	if !ok {
		return
	}
	rows, err := model.ListAnnouncementHistory(c.Request.Context(), cursor, announcementPageSize+1)
	if err != nil {
		announcementError(c, err, common.NewMessage("Could not load announcements. Try again."))
		return
	}
	var next int64
	if len(rows) > announcementPageSize {
		rows = rows[:announcementPageSize]
		next = rows[len(rows)-1].ID
	}
	type historyItem struct {
		model.AnnouncementProgress
		Changes []model.AnnouncementModelChange `json:"changes,omitempty"`
	}
	history := make([]historyItem, 0, len(rows))
	for _, row := range rows {
		changes, err := announcementChanges(row.Announcement)
		if err != nil {
			announcementError(c, err, common.NewMessage("Could not load announcements. Try again."))
			return
		}
		history = append(history, historyItem{AnnouncementProgress: row, Changes: changes})
	}
	common.ApiSuccess(c, gin.H{"items": history, "next": next})
}

func GetAnnouncementRecipients(c *gin.Context) {
	before, ok := announcementCursor(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	state := c.Query("state")
	if err != nil || id <= 0 || !slices.Contains([]string{"", model.DeliveryPending, model.DeliverySending, model.DeliverySent, model.DeliverySkipped, model.DeliveryFailed, model.DeliveryUncertain, model.DeliveryInApp}, state) {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Refresh the page to see announcements"))
		return
	}
	rows, err := model.ListAnnouncementReceipts(c.Request.Context(), id, before, state, announcementPageSize+1)
	if err != nil {
		announcementError(c, err, common.NewMessage("Could not load announcements. Try again."))
		return
	}
	next := 0
	if len(rows) > announcementPageSize {
		rows = rows[:announcementPageSize]
		next = rows[len(rows)-1].UserID
	}
	common.ApiSuccess(c, gin.H{"items": rows, "next": next})
}

func RetryAnnouncement(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Announcement not found"))
		return
	}
	count, err := model.RetryAnnouncementDeliveries(c.Request.Context(), id)
	if err != nil {
		announcementError(c, err, common.NewMessage("Could not retry the reminders. Try again."))
		return
	}
	if count != 0 {
		service.WakeAnnouncementDelivery()
	}
	common.ApiSuccess(c, gin.H{"queued": count})
}
