package recorder

import (
	"context"
	"net/url"
)

// LiveInfo 是平台直播间信息的最小集合.
type LiveInfo struct {
	HostName string
	RoomName string
	Living   bool
}

// StreamInfo 是平台提供的一路直播流信息.
type StreamInfo struct {
	URL     *url.URL
	Format  string
	Quality string
	Codec   string
	Headers map[string]string
}

// Live 是各直播平台需要实现的最小接口.
type Live interface {
	PlatformName() string
	GetInfo(ctx context.Context) (*LiveInfo, error)
	GetStreamInfos(ctx context.Context) ([]*StreamInfo, error)
}

// LiveFactory 根据直播间地址创建平台实现.
type LiveFactory func(rawURL string) (Live, error)
