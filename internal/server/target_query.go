package server

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
)

type targetQuery struct {
	Search    string
	SortBy    string
	SortOrder string
}

func parseTargetQuery(c *gin.Context) targetQuery {
	search := strings.TrimSpace(c.Query("search"))
	sortBy := strings.TrimSpace(c.Query("sort_by"))
	if sortBy != "platform" && sortBy != "status" {
		sortBy = ""
	}
	sortOrder := strings.ToLower(strings.TrimSpace(c.Query("sort_order")))
	if sortOrder != "desc" {
		sortOrder = "asc"
	}
	return targetQuery{
		Search:    search,
		SortBy:    sortBy,
		SortOrder: sortOrder,
	}
}

func (q targetQuery) empty() bool {
	return q.Search == "" && q.SortBy == ""
}

func (q targetQuery) apply(targets []targetDTO) []targetDTO {
	result := make([]targetDTO, 0, len(targets))
	needle := strings.ToLower(q.Search)
	for _, target := range targets {
		if needle != "" &&
			!strings.Contains(strings.ToLower(target.HostName), needle) &&
			!strings.Contains(strings.ToLower(target.RoomName), needle) &&
			!strings.Contains(strings.ToLower(target.URL), needle) {
			continue
		}
		result = append(result, target)
	}
	if q.SortBy == "" {
		return result
	}
	sort.SliceStable(result, func(i, j int) bool {
		left, right := result[i], result[j]
		cmp := 0
		switch q.SortBy {
		case "platform":
			cmp = strings.Compare(strings.ToLower(left.Platform), strings.ToLower(right.Platform))
			if cmp == 0 {
				cmp = strings.Compare(left.Platform, right.Platform)
			}
		case "status":
			leftRank, rightRank := targetStatusRank(left), targetStatusRank(right)
			switch {
			case leftRank < rightRank:
				cmp = -1
			case leftRank > rightRank:
				cmp = 1
			}
		}
		if q.SortOrder == "desc" {
			return cmp > 0
		}
		return cmp < 0
	})
	return result
}

func (q targetQuery) transform(data []byte) ([]byte, error) {
	var targets []targetDTO
	if err := json.Unmarshal(data, &targets); err != nil {
		return nil, err
	}
	return json.Marshal(q.apply(targets))
}

func targetStatusRank(target targetDTO) int {
	switch {
	case !target.Enabled:
		return 6
	case target.Recording:
		return 0
	case target.RecordingPreparing:
		return 1
	case target.Initializing:
		return 2
	case target.Live:
		return 3
	case target.LastError != "":
		return 4
	default:
		return 5
	}
}
