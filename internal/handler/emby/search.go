package emby

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// ==================== Search / Hints ====================
//
// Hills / Yamby / VidHub / Infuse / SenPlayer / Fileball / Emby Web 搜索框调用
// GET /Search/Hints?SearchTerm=xxx&UserId=xxx&Limit=N。

// SearchHint 是 Emby SearchHint 的标准子集。
type SearchHint struct {
	ItemId          string `json:"ItemId"`
	Id              string `json:"Id"`
	Name            string `json:"Name"`
	Type            string `json:"Type"`
	MediaType       string `json:"MediaType,omitempty"`
	ProductionYear  int    `json:"ProductionYear,omitempty"`
	RunTimeTicks    int64  `json:"RunTimeTicks,omitempty"`
	PrimaryImageTag string `json:"PrimaryImageTag,omitempty"`
	Series          string `json:"Series,omitempty"`
	SeriesId        string `json:"SeriesId,omitempty"`
}

// SearchHintResult 对应 /Search/Hints 的响应。
type SearchHintResult struct {
	SearchHints      []SearchHint `json:"SearchHints"`
	TotalRecordCount int          `json:"TotalRecordCount"`
}

// SearchHintsHandler 对应 GET /Search/Hints。
func (h *Handler) SearchHintsHandler(c *gin.Context) {
	h = h.browse(c)
	term := strings.TrimSpace(queryInsensitive(c, "SearchTerm", "Query"))
	limit := getIntQuery(c, "Limit", 30)
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	includeTypesRaw := queryInsensitive(c, "IncludeItemTypes")
	want := h.decideTypes(splitMulti(includeTypesRaw))
	includePeople := strings.EqualFold(queryInsensitive(c, "IncludePeople"), "true") || want.person

	hints := make([]SearchHint, 0, limit)
	if term != "" {
		if want.movie || want.episode || includeTypesRaw == "" {
			if list, _, err := h.mediaRepo.Search(term, 1, limit); err == nil {
				for i := range list {
					hints = append(hints, hintFromItem(h.mapMediaToItem(&list[i], nil)))
				}
			}
		}
		if want.series || includeTypesRaw == "" {
			if list, _, err := h.seriesRepo.SearchSeries(term, 1, limit); err == nil {
				for i := range list {
					hints = append(hints, hintFromItem(h.mapSeriesToItem(&list[i], nil)))
				}
			}
		}
		if (want.boxSet || includeTypesRaw == "") && h.collectionRepo != nil {
			if colls, err := h.collectionRepo.Search(term, 10); err == nil {
				for i := range colls {
					hints = append(hints, hintFromItem(h.mapCollectionToItem(&colls[i])))
				}
			}
		}
		if includePeople && h.personRepo != nil {
			if people, err := h.personRepo.Search(term, 10); err == nil {
				for i := range people {
					hints = append(hints, hintFromItem(h.mapPersonToItem(&people[i])))
				}
			}
		}
	}
	if len(hints) > limit {
		hints = hints[:limit]
	}

	c.JSON(http.StatusOK, SearchHintResult{
		SearchHints:      hints,
		TotalRecordCount: len(hints),
	})
}

func hintFromItem(it BaseItemDto) SearchHint {
	mediaType := it.MediaType
	if mediaType == "" && (it.Type == "Movie" || it.Type == "Episode") {
		mediaType = "Video"
	}
	return SearchHint{
		ItemId:          it.Id,
		Id:              it.Id,
		Name:            it.Name,
		Type:            it.Type,
		MediaType:       mediaType,
		ProductionYear:  it.ProductionYear,
		RunTimeTicks:    it.RunTimeTicks,
		PrimaryImageTag: it.ImageTags["Primary"],
		Series:          it.SeriesName,
		SeriesId:        it.SeriesId,
	}
}
