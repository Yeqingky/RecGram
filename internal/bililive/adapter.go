// Package bililive 将裁剪引入的 bililive-go 平台实现适配为 recorder.Live.
package bililive

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/Yeqingky/RecGram/internal/bililive/configs"
	"github.com/Yeqingky/RecGram/internal/bililive/live"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/acfun"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/bilibili"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/cc"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/douyin"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/douyu"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/hongdoufm"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/huajiao"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/huya"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/kuaishou"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/lang"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/m3u8"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/missevan"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/openrec"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/qq"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/sooplive"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/twitch"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/weibolive"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/xiaohongshu"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/yizhibo"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/yy"
	_ "github.com/Yeqingky/RecGram/internal/bililive/live/zhanqi"
	"github.com/Yeqingky/RecGram/internal/recorder"
)

var configOnce sync.Once

func ensureConfig() {
	configOnce.Do(func() {
		if configs.GetCurrentConfig() == nil {
			cfg := configs.NewConfig()
			cfg.File = ""
			cfg.RPC.Enable = false
			configs.SetCurrentConfig(cfg)
		}
	})
}

// New 根据直播间地址创建对应平台实现.
func New(rawURL string) (recorder.Live, error) {
	ensureConfig()
	urlStr := strings.TrimSpace(rawURL)
	if urlStr == "" {
		return nil, errors.New("直播间地址不能为空")
	}
	u, err := url.Parse(urlStr)
	if err != nil {
		return nil, fmt.Errorf("解析直播间地址失败: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("直播间地址必须使用 http 或 https")
	}
	raw, err := live.NewDirect(&configs.LiveRoom{Url: urlStr, IsListening: true})
	if err != nil {
		return nil, err
	}
	return &platformLive{raw: raw, url: urlStr}, nil
}

type platformLive struct {
	raw live.Live
	url string
}

func (p *platformLive) PlatformName() string {
	return p.raw.GetPlatformCNName()
}

func (p *platformLive) GetInfo(context.Context) (*recorder.LiveInfo, error) {
	info, err := p.raw.GetInfo()
	if err != nil {
		return nil, err
	}
	return &recorder.LiveInfo{
		HostName: info.HostName,
		RoomName: info.RoomName,
		Living:   info.Status,
	}, nil
}

func (p *platformLive) GetStreamInfos(context.Context) ([]*recorder.StreamInfo, error) {
	infos, err := p.raw.GetStreamInfos()
	if errors.Is(err, live.ErrNotImplemented) {
		urls, urlErr := p.raw.GetStreamUrls()
		if urlErr != nil {
			return nil, urlErr
		}
		result := make([]*recorder.StreamInfo, 0, len(urls))
		for _, u := range urls {
			if u == nil {
				continue
			}
			result = append(result, &recorder.StreamInfo{URL: u})
		}
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]*recorder.StreamInfo, 0, len(infos))
	for _, info := range infos {
		if info == nil || info.Url == nil {
			continue
		}
		result = append(result, &recorder.StreamInfo{
			URL:     info.Url,
			Format:  info.Format,
			Quality: info.Quality,
			Codec:   info.Codec,
			Headers: info.HeadersForDownloader,
		})
	}
	return result, nil
}
