package emby

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
)

// ==================== 用户-条目交互 ====================
//
// Emby 客户端做"加收藏 / 标记已看 / 读写 UserData"时会走这些接口：
//
//   POST   /Users/{userId}/FavoriteItems/{itemId}    -> 加收藏（支持 Movie / Episode / Series / Season）
//   DELETE /Users/{userId}/FavoriteItems/{itemId}    -> 取消收藏
//   POST   /Users/{userId}/PlayedItems/{itemId}      -> 标记已播放（支持单集、整季、整剧）
//   DELETE /Users/{userId}/PlayedItems/{itemId}      -> 标记未播放
//   GET    /Users/{userId}/Items/{itemId}/UserData   -> 查询 UserData
//   POST   /Users/{userId}/Items/{itemId}/UserData   -> 更新 UserData

// AddFavoriteHandler POST /Users/{userId}/FavoriteItems/{itemId}
func (h *Handler) AddFavoriteHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	uuid := h.resolveID(c.Param("itemId"))
	if userID == "" || uuid == "" {
		c.JSON(http.StatusBadRequest, gin.H{"Error": "Invalid params"})
		return
	}
	if !h.favoriteRepo.Exists(userID, uuid) {
		if err := h.favoriteRepo.Add(&model.Favorite{UserID: userID, MediaID: uuid}); err != nil {
			h.logger.Warnf("[emby] add favorite failed user=%s item=%s err=%v", userID, uuid, err)
			c.JSON(http.StatusInternalServerError, gin.H{"Error": err.Error()})
			return
		}
	}
	h.writeUserData(c, userID, uuid)
}

// RemoveFavoriteHandler DELETE /Users/{userId}/FavoriteItems/{itemId}
func (h *Handler) RemoveFavoriteHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	uuid := h.resolveID(c.Param("itemId"))
	if userID == "" || uuid == "" {
		c.JSON(http.StatusBadRequest, gin.H{"Error": "Invalid params"})
		return
	}
	if err := h.favoriteRepo.Remove(userID, uuid); err != nil {
		h.logger.Warnf("[emby] remove favorite failed user=%s item=%s err=%v", userID, uuid, err)
	}
	h.writeUserData(c, userID, uuid)
}

// MarkPlayedHandler POST /Users/{userId}/PlayedItems/{itemId}
func (h *Handler) MarkPlayedHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	uuid := h.resolveID(c.Param("itemId"))
	if userID == "" || uuid == "" {
		c.JSON(http.StatusBadRequest, gin.H{"Error": "Invalid params"})
		return
	}
	if err := h.setItemPlayedState(userID, uuid, true, -1); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Item not found"})
		return
	}
	h.writeUserData(c, userID, uuid)
}

// MarkUnplayedHandler DELETE /Users/{userId}/PlayedItems/{itemId}
func (h *Handler) MarkUnplayedHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	uuid := h.resolveID(c.Param("itemId"))
	if userID == "" || uuid == "" {
		c.JSON(http.StatusBadRequest, gin.H{"Error": "Invalid params"})
		return
	}
	_ = h.setItemPlayedState(userID, uuid, false, 0)
	h.writeUserData(c, userID, uuid)
}

// GetUserDataHandler GET /Users/{userId}/Items/{itemId}/UserData
func (h *Handler) GetUserDataHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	rawID := c.Param("itemId")
	if rawID == "" {
		rawID = c.Param("id")
	}
	uuid := h.resolveID(rawID)
	if userID == "" || uuid == "" {
		c.JSON(http.StatusBadRequest, gin.H{"Error": "Invalid params"})
		return
	}
	h.writeUserData(c, userID, uuid)
}

type updateUserDataRequest struct {
	PlaybackPositionTicks *int64 `json:"PlaybackPositionTicks"`
	Played                *bool  `json:"Played"`
	IsFavorite            *bool  `json:"IsFavorite"`
}

// UpdateUserDataHandler POST /Users/{userId}/Items/{itemId}/UserData
func (h *Handler) UpdateUserDataHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	rawID := c.Param("itemId")
	if rawID == "" {
		rawID = c.Param("id")
	}
	uuid := h.resolveID(rawID)
	if userID == "" || uuid == "" {
		c.JSON(http.StatusBadRequest, gin.H{"Error": "Invalid params"})
		return
	}
	var req updateUserDataRequest
	_ = c.ShouldBindJSON(&req)

	if req.IsFavorite != nil {
		if *req.IsFavorite {
			if !h.favoriteRepo.Exists(userID, uuid) {
				_ = h.favoriteRepo.Add(&model.Favorite{UserID: userID, MediaID: uuid})
			}
		} else {
			_ = h.favoriteRepo.Remove(userID, uuid)
		}
	}
	if req.Played != nil || req.PlaybackPositionTicks != nil {
		pos := float64(-1)
		if req.PlaybackPositionTicks != nil {
			pos = ticksToSeconds(*req.PlaybackPositionTicks)
		}
		played := false
		if req.Played != nil {
			played = *req.Played
		}
		_ = h.setItemPlayedState(userID, uuid, played, pos)
	}
	h.writeUserData(c, userID, uuid)
}

// setItemPlayedState 支持 Media、Series（整剧所有集）、Virtual Season（整季所有集）。
// positionSec < 0 且 played=true 时进度拉满。
func (h *Handler) setItemPlayedState(userID, uuid string, played bool, positionSec float64) error {
	upsertMedia := func(m *model.Media) {
		duration := m.Duration
		if duration <= 0 && m.Runtime > 0 {
			duration = float64(m.Runtime) * 60
		}
		pos := positionSec
		if pos < 0 {
			if played {
				pos = duration
			} else {
				pos = 0
			}
		}
		_ = h.watchRepo.Upsert(&model.WatchHistory{
			UserID:    userID,
			MediaID:   m.ID,
			Position:  pos,
			Duration:  duration,
			Completed: played,
			UpdatedAt: time.Now(),
		})
	}

	// 1. Virtual Season
	if seriesUUID, seasonNum, ok := parseVirtualSeasonUUID(uuid); ok {
		eps, err := h.mediaRepo.ListBySeriesAndSeason(seriesUUID, seasonNum)
		if err != nil {
			return err
		}
		for i := range eps {
			upsertMedia(&eps[i])
		}
		return nil
	}

	// 2. Series
	if _, err := h.seriesRepo.FindByIDOnly(uuid); err == nil {
		eps, err := h.mediaRepo.ListBySeriesID(uuid)
		if err != nil {
			return err
		}
		for i := range eps {
			upsertMedia(&eps[i])
		}
		return nil
	}

	// 3. Media
	m, err := h.mediaRepo.FindByID(uuid)
	if err != nil {
		return err
	}
	upsertMedia(m)
	return nil
}

// writeUserData 统一返回最新的 UserItemData（兼容 Media / Series / Season），并推送 WebSocket 事件。
func (h *Handler) writeUserData(c *gin.Context, userID, uuid string) {
	emit := func(ud *UserItemData) {
		if h.wsHub != nil && c.Request.Method != http.MethodGet && ud != nil {
			h.wsHub.BroadcastUserDataChanged(userID, h.idMap.ToEmbyID(userID), h.idMap.ToEmbyID(uuid), ud)
		}
	}
	if seriesUUID, seasonNum, ok := parseVirtualSeasonUUID(uuid); ok {
		if s, err := h.seriesRepo.FindByIDOnly(seriesUUID); err == nil {
			dto := h.buildSingleSeasonDTO(userID, s, seasonNum)
			emit(dto.UserData)
			c.JSON(http.StatusOK, dto.UserData)
			return
		}
	}
	if s, err := h.seriesRepo.FindByIDOnly(uuid); err == nil {
		ud := h.buildSeriesUserItemData(userID, s)
		emit(ud)
		c.JSON(http.StatusOK, ud)
		return
	}
	if m, err := h.mediaRepo.FindByID(uuid); err == nil {
		ud := h.buildUserItemData(userID, m)
		if ud == nil {
			ud = &UserItemData{Key: uuid}
		}
		emit(ud)
		c.JSON(http.StatusOK, ud)
		return
	}
	ud := &UserItemData{
		Key:        uuid,
		IsFavorite: h.favoriteRepo.Exists(userID, uuid),
	}
	emit(ud)
	c.JSON(http.StatusOK, ud)
}
