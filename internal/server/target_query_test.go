package server

import (
	"fmt"
	"testing"
)

func TestTargetQuerySearchMatchesHostRoomAndURL(t *testing.T) {
	targets := []targetDTO{
		{ID: 1, HostName: "AlphaHost", RoomName: "一号房间", URL: "https://example.com/one"},
		{ID: 2, HostName: "主播乙", RoomName: "AlphaRoom", URL: "https://example.com/two"},
		{ID: 3, HostName: "主播丙", RoomName: "三号房间", URL: "https://alpha.example.com/three"},
		{ID: 4, HostName: "主播丁", RoomName: "四号房间", URL: "https://example.com/four"},
	}
	query := targetQuery{Search: "alpha"}
	filtered := query.apply(targets)
	if len(filtered) != 3 || filtered[0].ID != 1 || filtered[1].ID != 2 || filtered[2].ID != 3 {
		t.Fatalf("搜索应按主播、房间和直播间地址匹配: %+v", filtered)
	}
}

func TestTargetQuerySortsGloballyByPlatformAndStatus(t *testing.T) {
	targets := make([]targetDTO, 0, 25)
	for i := 0; i < 25; i++ {
		targets = append(targets, targetDTO{
			ID:        int64(i + 1),
			Platform:  fmt.Sprintf("平台-%02d", 24-i),
			HostName:  fmt.Sprintf("主播%d", i+1),
			URL:       fmt.Sprintf("https://example.com/live/%d", i+1),
			Enabled:   true,
			Recording: i%5 == 0,
			Live:      i%5 == 1,
			LastError: func() string {
				if i%5 == 2 {
					return "连接失败"
				}
				return ""
			}(),
		})
	}

	platformAsc := (targetQuery{SortBy: "platform", SortOrder: "asc"}).apply(targets)
	if len(platformAsc) != 25 {
		t.Fatalf("平台排序结果数量 = %d, 期望 25", len(platformAsc))
	}
	for i := 1; i < len(platformAsc); i++ {
		if platformAsc[i-1].Platform > platformAsc[i].Platform {
			t.Fatalf("平台升序排序异常: %q > %q", platformAsc[i-1].Platform, platformAsc[i].Platform)
		}
	}
	if platformAsc[0].ID != 25 || platformAsc[24].ID != 1 {
		t.Fatalf("平台排序应覆盖全部数据: first=%+v last=%+v", platformAsc[0], platformAsc[24])
	}
	platformDesc := (targetQuery{SortBy: "platform", SortOrder: "desc"}).apply(targets)
	if platformDesc[0].ID != 1 || platformDesc[24].ID != 25 {
		t.Fatalf("平台降序排序异常: first=%+v last=%+v", platformDesc[0], platformDesc[24])
	}

	statusAsc := (targetQuery{SortBy: "status", SortOrder: "asc"}).apply(targets)
	lastRank := -1
	for _, target := range statusAsc {
		rank := targetStatusRank(target)
		if rank < lastRank {
			t.Fatalf("状态升序排序异常: rank %d < %d", rank, lastRank)
		}
		lastRank = rank
	}
	if statusAsc[0].Recording != true {
		t.Fatalf("状态升序应优先录制中任务: %+v", statusAsc[0])
	}
	statusDesc := (targetQuery{SortBy: "status", SortOrder: "desc"}).apply(targets)
	lastRank = 100
	for _, target := range statusDesc {
		rank := targetStatusRank(target)
		if rank > lastRank {
			t.Fatalf("状态降序排序异常: rank %d > %d", rank, lastRank)
		}
		lastRank = rank
	}
	if targetStatusRank(statusDesc[0]) != 5 {
		t.Fatalf("状态降序应优先未开播任务: %+v", statusDesc[0])
	}
}

func TestTargetQueryKeepsStableOrderWhenNoSort(t *testing.T) {
	targets := []targetDTO{{ID: 3, Enabled: true}, {ID: 1, Enabled: true}, {ID: 2, Enabled: true}}
	filtered := (targetQuery{Search: ""}).apply(targets)
	if len(filtered) != 3 || filtered[0].ID != 3 || filtered[1].ID != 1 || filtered[2].ID != 2 {
		t.Fatalf("未排序时应保持原有顺序: %+v", filtered)
	}
}
