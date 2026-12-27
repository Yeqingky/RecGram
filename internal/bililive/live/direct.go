package live

import (
	"context"
	"errors"
	"net/url"

	"github.com/Yeqingky/RecGram/internal/bililive/configs"
)

// NewDirect 根据房间配置直接构建平台实现, 不启动内部调度器.
func NewDirect(room *configs.LiveRoom) (Live, error) {
	if room == nil {
		return nil, ErrRoomUrlIncorrect
	}
	u, err := url.Parse(room.Url)
	if err != nil {
		return nil, err
	}
	builder, ok := resolveBuilder(u)
	if !ok {
		return nil, errors.New("not support this url")
	}
	l, err := builder.Build(u)
	if err != nil {
		return nil, err
	}
	if err := l.UpdateLiveOptionsbyConfig(context.Background(), room); err != nil {
		return nil, err
	}
	return l, nil
}
