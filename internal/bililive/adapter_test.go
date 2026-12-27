package bililive

import "testing"

func TestNewSupportsAllPlatforms(t *testing.T) {
	cases := []struct {
		url      string
		platform string
	}{
		{"https://live.acfun.cn/live/123", "acfun"},
		{"https://live.bilibili.com/1", "哔哩哔哩"},
		{"https://cc.163.com/123", "CC直播"},
		{"https://live.douyin.com/123", "抖音"},
		{"https://www.douyu.com/123", "斗鱼"},
		{"https://www.hongdoufm.com/room/123", "克拉克拉"},
		{"https://www.huajiao.com/user/123", "花椒"},
		{"https://www.huya.com/123", "虎牙"},
		{"https://live.kuaishou.com/u/123", "快手"},
		{"https://www.lang.live/room/123", "浪live"},
		{"https://example.com/live/stream.m3u8", "自定义M3U8"},
		{"https://fm.missevan.com/live/123", "猫耳"},
		{"https://www.openrec.tv/live/123", "openrec"},
		{"https://egame.qq.com/123", "企鹅电竞"},
		{"https://play.sooplive.com/123", "SOOP"},
		{"https://www.twitch.tv/123", "twitch"},
		{"https://weibo.com/l/wblive/p/show/1234", "微博直播"},
		{"https://www.xiaohongshu.com/livestream/123", "小红书"},
		{"https://www.yizhibo.com/l/123.html", "一直播"},
		{"https://www.yy.com/123", "YY直播"},
		{"https://www.zhanqi.tv/123", "战旗"},
	}
	for _, tc := range cases {
		live, err := New(tc.url)
		if err != nil {
			t.Fatalf("New(%q) error = %v", tc.url, err)
		}
		if got := live.PlatformName(); got != tc.platform {
			t.Fatalf("New(%q) platform = %q, want %q", tc.url, got, tc.platform)
		}
	}
	if _, err := New("https://example.com/not-supported"); err == nil {
		t.Fatal("expected unsupported url error")
	}
}
