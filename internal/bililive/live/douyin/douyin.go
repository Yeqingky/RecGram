// 抖音直播平台实现.
//
// 参考与致谢:
//   - bililive-go v0.7.x (https://github.com/bililive-go/bililive-go) 的 src/live/douyin 实现 (GPL-3.0)
//   - biliLive-tools (https://github.com/renmu123/biliLive-tools) 的抖音接口参数与页面解析思路
//   - DouyinLiveRecorder (https://github.com/ihmily/DouyinLiveRecorder) 的 webcast/room/web/enter 请求参数
//
// 实现方式: 直接请求抖音直播页面并解析 React Flight (self.__pace_f) SSR 数据,
// 并以 webcast/room/web/enter 接口作为回退, 不依赖外部服务.
package douyin

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Yeqingky/RecGram/internal/bililive/live"
	"github.com/Yeqingky/RecGram/internal/bililive/live/internal"
)

const (
	domain       = "live.douyin.com"
	domainForApp = "v.douyin.com"
	cnName       = "抖音"

	userAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	requestTimeout = 15 * time.Second

	maxPageBodyBytes = 8 << 20
	maxAPIBodyBytes  = 2 << 20
)

var (
	shortLinkRoomPattern  = regexp.MustCompile(`live\.douyin\.com/(\d{4,})`)
	shortLinkFieldPattern = regexp.MustCompile(`(?i)web_?rid[^0-9]{1,12}(\d{4,})`)
)

func init() {
	live.Register(domain, new(builder))
	live.Register(domainForApp, new(builder))
}

type builder struct{}

func (b *builder) Build(u *url.URL) (live.Live, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &Live{
		BaseLive: internal.NewBaseLive(u),
		client:   &http.Client{Timeout: requestTimeout, Jar: jar},
	}, nil
}

type Live struct {
	internal.BaseLive
	client *http.Client
	mu     sync.Mutex
	roomID string
}

func (l *Live) GetPlatformCNName() string {
	return cnName
}

func (l *Live) GetInfo() (*live.Info, error) {
	webRID, err := l.ensureRoomID()
	if err != nil {
		return nil, err
	}
	state, err := l.fetchRoomState(webRID)
	if err != nil {
		return nil, err
	}
	hostName := state.HostName
	if hostName == "" {
		hostName = "抖音用户"
	}
	roomName := state.RoomName
	if roomName == "" {
		roomName = hostName
	}
	return &live.Info{
		Live:     l,
		HostName: hostName,
		RoomName: roomName,
		Status:   state.Living,
	}, nil
}

func (l *Live) GetStreamInfos() ([]*live.StreamUrlInfo, error) {
	webRID, err := l.ensureRoomID()
	if err != nil {
		return nil, err
	}
	state, err := l.fetchRoomState(webRID)
	if err != nil {
		return nil, err
	}
	infos := streamInfosFromState(state)
	if len(infos) == 0 {
		return nil, errors.New("抖音未返回可用的直播流")
	}
	return infos, nil
}

func (l *Live) ensureRoomID() (string, error) {
	if l == nil || l.Url == nil {
		return "", live.ErrRoomUrlIncorrect
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.roomID != "" {
		return l.roomID, nil
	}
	host := strings.ToLower(l.Url.Hostname())
	if host == domain {
		rid := webRIDFromURL(l.Url)
		if rid == "" {
			return "", live.ErrRoomUrlIncorrect
		}
		l.roomID = rid
		return rid, nil
	}
	if host != domainForApp {
		return "", live.ErrRoomUrlIncorrect
	}
	rid, err := l.resolveShortLink()
	if err != nil {
		return "", err
	}
	l.roomID = rid
	return rid, nil
}

func webRIDFromURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	for _, segment := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if isDigits(segment) {
			return segment
		}
	}
	if rid := strings.TrimSpace(u.Query().Get("live_web_rid")); isDigits(rid) {
		return rid
	}
	return ""
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (l *Live) resolveShortLink() (string, error) {
	pageURL := l.Url.String()
	resp, err := l.doRequest(http.MethodGet, pageURL, pageURL, "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	if err != nil {
		return "", fmt.Errorf("解析抖音短链失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("解析抖音短链失败: HTTP %d", resp.StatusCode)
	}
	if resp.Request != nil && resp.Request.URL != nil {
		if rid := webRIDFromURL(resp.Request.URL); rid != "" {
			return rid, nil
		}
		if match := shortLinkRoomPattern.FindStringSubmatch(resp.Request.URL.String()); len(match) == 2 {
			return match[1], nil
		}
	}
	body, err := readLimitedBody(resp, maxAPIBodyBytes)
	if err != nil {
		return "", fmt.Errorf("解析抖音短链失败: %w", err)
	}
	if match := shortLinkRoomPattern.FindSubmatch(body); len(match) == 2 {
		return string(match[1]), nil
	}
	if match := shortLinkFieldPattern.FindSubmatch(body); len(match) == 2 {
		return string(match[1]), nil
	}
	return "", errors.New("无法从抖音短链解析直播间房间号")
}

func (l *Live) fetchRoomState(webRID string) (roomState, error) {
	l.applyConfiguredCookies()
	var apiErr error
	if l.hasTTWIDCookie() {
		state, err := l.fetchFromAPI(webRID)
		if err == nil {
			if state.HostName != "" {
				return state, nil
			}
			pageState, pageErr := l.fetchFromPage(webRID)
			if pageErr == nil {
				return pageState, nil
			}
			return state, nil
		}
		apiErr = err
	}
	pageState, pageErr := l.fetchFromPage(webRID)
	if pageErr == nil {
		return pageState, nil
	}
	if apiErr == nil {
		apiState, retryErr := l.fetchFromAPI(webRID)
		if retryErr == nil {
			return apiState, nil
		}
		apiErr = retryErr
	}
	if apiErr != nil {
		return roomState{}, fmt.Errorf("%v; 抖音接口回退失败: %v", pageErr, apiErr)
	}
	return roomState{}, pageErr
}

func (l *Live) fetchFromPage(webRID string) (roomState, error) {
	pageURL := "https://" + domain + "/" + url.PathEscape(webRID)
	resp, err := l.doRequest(http.MethodGet, pageURL, pageURL, "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	if err != nil {
		return roomState{}, fmt.Errorf("请求抖音直播间页面失败: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return roomState{}, fmt.Errorf("抖音直播间不存在 (HTTP 404): %w", live.ErrRoomNotExist)
	default:
		return roomState{}, fmt.Errorf("请求抖音直播间页面失败: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp, maxPageBodyBytes)
	if err != nil {
		return roomState{}, fmt.Errorf("读取抖音直播间页面失败: %w", err)
	}
	return parsePageState(body)
}

func (l *Live) fetchFromAPI(webRID string) (roomState, error) {
	query := url.Values{}
	query.Set("aid", "6383")
	query.Set("app_name", "douyin_web")
	query.Set("live_id", "1")
	query.Set("device_platform", "web")
	query.Set("language", "zh-CN")
	query.Set("enter_from", "web_live")
	query.Set("cookie_enabled", "true")
	query.Set("screen_width", "1920")
	query.Set("screen_height", "1080")
	query.Set("browser_language", "zh-CN")
	query.Set("browser_platform", "Win32")
	query.Set("browser_name", "Chrome")
	query.Set("browser_version", "131.0.0.0")
	query.Set("web_rid", webRID)
	endpoint := "https://" + domain + "/webcast/room/web/enter/?" + query.Encode()
	pageURL := "https://" + domain + "/" + url.PathEscape(webRID)
	resp, err := l.doRequest(http.MethodGet, endpoint, pageURL, "application/json, text/plain, */*")
	if err != nil {
		return roomState{}, fmt.Errorf("请求抖音接口失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return roomState{}, fmt.Errorf("请求抖音接口失败: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp, maxAPIBodyBytes)
	if err != nil {
		return roomState{}, fmt.Errorf("读取抖音接口响应失败: %w", err)
	}
	return parseRoomEnterBody(body)
}

func (l *Live) doRequest(method, endpoint, referer, accept string) (*http.Response, error) {
	if l.client == nil {
		return nil, errors.New("抖音 HTTP 客户端未初始化")
	}
	req, err := http.NewRequest(method, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("Cache-Control", "no-cache")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	l.applyConfiguredCookies()
	return l.client.Do(req)
}

func (l *Live) applyConfiguredCookies() {
	if l.client == nil || l.client.Jar == nil {
		return
	}
	opts := l.GetOptions()
	if opts == nil || opts.Cookies == nil {
		return
	}
	liveURL := &url.URL{Scheme: "https", Host: domain, Path: "/"}
	for _, u := range []*url.URL{liveURL, l.Url} {
		if u == nil {
			continue
		}
		cookies := opts.Cookies.Cookies(u)
		if len(cookies) > 0 {
			l.client.Jar.SetCookies(u, cookies)
		}
	}
}

func (l *Live) hasTTWIDCookie() bool {
	if l.client == nil || l.client.Jar == nil {
		return false
	}
	u := &url.URL{Scheme: "https", Host: domain, Path: "/"}
	for _, cookie := range l.client.Jar.Cookies(u) {
		if cookie.Name == "ttwid" && strings.TrimSpace(cookie.Value) != "" {
			return true
		}
	}
	return false
}

func readLimitedBody(resp *http.Response, limit int64) ([]byte, error) {
	if resp == nil || resp.Body == nil {
		return nil, errors.New("响应为空")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("响应内容超过上限 (%d 字节)", limit)
	}
	return body, nil
}
