// 本文件中的抖音页面数据解析参考了 bililive-go v0.7.x 与 biliLive-tools 的抖音实现 (GPL-3.0),
// 具体来源与致谢见 douyin.go 文件头.
package douyin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/Yeqingky/RecGram/internal/bililive/live"
	"github.com/tidwall/gjson"
)

const pacePushPrefix = "self.__pace_f.push([1,"

type roomState struct {
	Living   bool
	HostName string
	RoomName string
	Streams  []streamCandidate
}

type streamDataChunk struct {
	Common struct {
		Stream string `json:"stream"`
	} `json:"common"`
	Data map[string]streamVariant `json:"data"`
}

type streamVariant struct {
	Main streamMain `json:"main"`
}

type streamMain struct {
	FLV       string `json:"flv"`
	HLS       string `json:"hls"`
	SDKParams string `json:"sdk_params"`
}

type streamCandidate struct {
	URL     string
	Quality string
	Name    string
	Format  string
	Codec   string
	Width   int
	Height  int
	Bitrate int
	FPS     float64
	Rank    int
}

type streamQualityMeta struct {
	Name       string
	Resolution string
	Bitrate    int
	FPS        float64
	Codec      string
}

type pageData struct {
	state   gjson.Result
	streams []streamDataChunk
}

var (
	qualityRanks = map[string]int{
		"origin": 7,
		"uhd":    6,
		"hd":     5,
		"sd":     4,
		"ld":     3,
		"md":     2,
		"ao":     1,
	}
	defaultQualityNames = map[string]string{
		"origin": "原画",
		"uhd":    "超清",
		"hd":     "高清",
		"sd":     "标清",
		"ld":     "流畅",
		"md":     "极速",
		"ao":     "仅音频",
	}
)

func parsePageState(body []byte) (roomState, error) {
	page := parseFlightPage(body)
	if !page.state.Exists() {
		return roomState{}, errors.New("未能从抖音页面解析直播间数据")
	}
	roomInfo := page.state.Get("roomStore.roomInfo")
	prompts := page.state.Get("detailExtra.errorPrompts").String()
	return buildRoomState(roomInfo, prompts, page.streams)
}

func parseFlightPage(body []byte) pageData {
	var result pageData
	var fallbackState gjson.Result
	for _, chunk := range extractFlightChunks(body) {
		raw, ok := flightPayload(chunk)
		if !ok {
			continue
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			continue
		}
		switch trimmed[0] {
		case '[':
			var items []json.RawMessage
			if err := json.Unmarshal(trimmed, &items); err != nil || len(items) < 4 {
				continue
			}
			var object map[string]json.RawMessage
			if err := json.Unmarshal(items[3], &object); err != nil {
				continue
			}
			if stateRaw, ok := object["state"]; ok {
				state := gjson.ParseBytes(stateRaw)
				if state.Get("roomStore").Exists() {
					result.state = state
				}
			} else if fallbackRaw, ok := object["initialState"]; ok && !fallbackState.Exists() {
				state := gjson.ParseBytes(fallbackRaw)
				if state.Get("roomStore").Exists() {
					fallbackState = state
				}
			}
		case '{':
			obj := gjson.ParseBytes(trimmed)
			if obj.Get("roomStore").Exists() {
				result.state = obj
				continue
			}
			if obj.Get("common").Exists() && obj.Get("data").Exists() {
				var streamChunk streamDataChunk
				if json.Unmarshal(trimmed, &streamChunk) == nil && len(streamChunk.Data) > 0 {
					result.streams = append(result.streams, streamChunk)
				}
			}
		}
	}
	if !result.state.Exists() && fallbackState.Exists() {
		result.state = fallbackState
	}
	return result
}

func extractFlightChunks(body []byte) []string {
	marker := []byte(pacePushPrefix)
	chunks := make([]string, 0, 32)
	offset := 0
	for {
		index := bytes.Index(body[offset:], marker)
		if index < 0 {
			break
		}
		start := offset + index + len(marker)
		for start < len(body) && (body[start] == ' ' || body[start] == '\t' || body[start] == '\r' || body[start] == '\n') {
			start++
		}
		if start >= len(body) || body[start] != '"' {
			offset = start
			continue
		}
		end := start + 1
		closed := false
		for end < len(body) {
			switch body[end] {
			case '\\':
				end += 2
				continue
			case '"':
				end++
				var chunk string
				if json.Unmarshal(body[start:end], &chunk) == nil {
					chunks = append(chunks, chunk)
				}
				offset = end
				closed = true
			}
			if closed {
				break
			}
			end++
		}
		if !closed {
			break
		}
	}
	return chunks
}

func flightPayload(chunk string) ([]byte, bool) {
	trimmed := strings.TrimSpace(chunk)
	if trimmed == "" {
		return nil, false
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return []byte(trimmed), true
	}
	colon := strings.IndexByte(trimmed, ':')
	if colon <= 0 || colon+1 >= len(trimmed) {
		return nil, false
	}
	rest := trimmed[colon+1:]
	if rest[0] == '{' || rest[0] == '[' {
		return []byte(rest), true
	}
	if (rest[0] == 'I' || rest[0] == 'i') && len(rest) > 1 && (rest[1] == '{' || rest[1] == '[') {
		return []byte(rest[1:]), true
	}
	return nil, false
}

func parseRoomEnterBody(body []byte) (roomState, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return roomState{}, errors.New("抖音接口返回空响应")
	}
	root := gjson.ParseBytes(body)
	if !root.Exists() {
		return roomState{}, errors.New("抖音接口返回无效响应")
	}
	code := root.Get("status_code").Int()
	if code == 30003 {
		return roomState{
			Living:   false,
			HostName: root.Get("data.user.nickname").String(),
			RoomName: "直播已结束",
		}, nil
	}
	if code != 0 {
		prompts := sanitizePrompt(root.Get("data.prompts").String())
		if prompts != "" {
			return roomState{}, fmt.Errorf("抖音接口返回异常: status_code=%d, %s", code, prompts)
		}
		return roomState{}, fmt.Errorf("抖音接口返回异常: status_code=%d", code)
	}
	data := root.Get("data")
	room := data.Get("data.0")
	if !room.Exists() {
		prompts := sanitizePrompt(data.Get("prompts").String())
		if prompts != "" {
			if strings.Contains(prompts, "结束") {
				return roomState{
					Living:   false,
					HostName: data.Get("user.nickname").String(),
					RoomName: prompts,
				}, nil
			}
			return roomState{}, fmt.Errorf("抖音直播间不可用: %s", prompts)
		}
		return roomState{}, errors.New("抖音接口未返回直播间数据")
	}
	streamURL := room.Get("stream_url")
	streamChunks := parseStreamDataString(streamURL.Get("live_core_sdk_data.pull_data.stream_data").String())
	hostName := data.Get("user.nickname").String()
	if hostName == "" {
		hostName = room.Get("owner.nickname").String()
	}
	roomName := room.Get("title").String()
	if roomName == "" {
		roomName = hostName
	}
	status := room.Get("status").Int()
	statusStr := room.Get("status_str").String()
	return roomState{
		Living:   status == 2 || statusStr == "2",
		HostName: hostName,
		RoomName: roomName,
		Streams:  buildStreamCandidates(streamURL, streamChunks),
	}, nil
}

func buildRoomState(roomInfo gjson.Result, prompts string, chunks []streamDataChunk) (roomState, error) {
	room := roomInfo.Get("room")
	status := room.Get("status").Int()
	statusStr := room.Get("status_str").String()
	hasRoom := room.Exists() && (room.Get("id_str").Exists() || statusStr != "" || status != 0)
	if !hasRoom {
		trimmed := sanitizePrompt(prompts)
		if trimmed != "" {
			if strings.Contains(trimmed, "结束") {
				return roomState{
					Living:   false,
					HostName: roomInfo.Get("anchor.nickname").String(),
					RoomName: trimmed,
				}, nil
			}
			return roomState{}, fmt.Errorf("抖音直播间不可用: %s", trimmed)
		}
		return roomState{}, errors.New("抖音页面未包含直播间信息")
	}
	hostName := roomInfo.Get("anchor.nickname").String()
	if hostName == "" {
		hostName = room.Get("owner.nickname").String()
	}
	roomName := room.Get("title").String()
	if roomName == "" {
		roomName = hostName
	}
	streamURL := room.Get("stream_url")
	return roomState{
		Living:   status == 2 || statusStr == "2",
		HostName: hostName,
		RoomName: roomName,
		Streams:  buildStreamCandidates(streamURL, chunks),
	}, nil
}

func parseStreamDataString(raw string) []streamDataChunk {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "{") {
		return nil
	}
	var chunk streamDataChunk
	if json.Unmarshal([]byte(raw), &chunk) != nil || len(chunk.Data) == 0 {
		return nil
	}
	return []streamDataChunk{chunk}
}

func parseQualityMetas(streamURL gjson.Result) map[string]streamQualityMeta {
	metas := make(map[string]streamQualityMeta)
	add := func(value gjson.Result) {
		key := strings.TrimSpace(value.Get("sdk_key").String())
		if key == "" {
			return
		}
		meta := streamQualityMeta{
			Name:       value.Get("name").String(),
			Resolution: value.Get("resolution").String(),
			Bitrate:    int(value.Get("v_bit_rate").Int() / 1000),
			FPS:        value.Get("fps").Float(),
			Codec:      value.Get("v_codec").String(),
		}
		if existing, ok := metas[key]; ok {
			if meta.Name == "" {
				meta.Name = existing.Name
			}
			if meta.Resolution == "" {
				meta.Resolution = existing.Resolution
			}
			if meta.Bitrate == 0 {
				meta.Bitrate = existing.Bitrate
			}
			if meta.FPS == 0 {
				meta.FPS = existing.FPS
			}
			if meta.Codec == "" {
				meta.Codec = existing.Codec
			}
		}
		metas[key] = meta
	}
	streamURL.Get("live_core_sdk_data.pull_data.options.qualities").ForEach(func(_, value gjson.Result) bool {
		add(value)
		return true
	})
	add(streamURL.Get("live_core_sdk_data.pull_data.options.default_quality"))
	return metas
}

type sdkParams struct {
	Codec      string  `json:"VCodec"`
	Bitrate    int     `json:"vbitrate"`
	Resolution string  `json:"resolution"`
	FPS        float64 `json:"fps"`
}

func parseSDKParams(raw string) sdkParams {
	var params sdkParams
	if strings.TrimSpace(raw) == "" {
		return params
	}
	_ = json.Unmarshal([]byte(raw), &params)
	return params
}

func buildStreamCandidates(streamURL gjson.Result, chunks []streamDataChunk) []streamCandidate {
	metas := parseQualityMetas(streamURL)
	candidates := make([]streamCandidate, 0, 16)
	seen := make(map[string]bool)

	add := func(quality, format, rawURL, sdkParamsRaw string, onlyAudio bool) {
		quality = strings.ToLower(strings.TrimSpace(quality))
		format = strings.ToLower(strings.TrimSpace(format))
		if quality == "" || (format != "flv" && format != "hls") {
			return
		}
		if quality == "ao" && format != "flv" {
			return
		}
		parsed := parseStreamURL(rawURL)
		if parsed == nil {
			return
		}
		if (onlyAudio || parsed.Query().Get("only_audio") == "1") && quality != "ao" {
			return
		}
		params := parseSDKParams(sdkParamsRaw)
		meta := metas[quality]
		codec := normalizeCodec(params.Codec)
		if codec == "" {
			codec = normalizeCodec(meta.Codec)
		}
		resolution := params.Resolution
		if resolution == "" {
			resolution = meta.Resolution
		}
		width, height := parseStreamResolution(resolution)
		bitrate := params.Bitrate / 1000
		if bitrate == 0 {
			bitrate = meta.Bitrate
		}
		fps := params.FPS
		if fps == 0 {
			fps = meta.FPS
		}
		name := meta.Name
		if name == "" {
			name = defaultQualityName(quality)
		}
		key := quality + "\x00" + format + "\x00" + parsed.String()
		if seen[key] {
			return
		}
		seen[key] = true
		candidates = append(candidates, streamCandidate{
			URL:     parsed.String(),
			Quality: quality,
			Name:    name,
			Format:  format,
			Codec:   codec,
			Width:   width,
			Height:  height,
			Bitrate: bitrate,
			FPS:     fps,
			Rank:    qualityRank(quality),
		})
	}

	for _, chunk := range chunks {
		for quality, variant := range chunk.Data {
			main := variant.Main
			if strings.EqualFold(quality, "ao") {
				if main.FLV != "" {
					add(quality, "flv", main.FLV, main.SDKParams, true)
				}
				continue
			}
			if main.FLV != "" {
				add(quality, "flv", main.FLV, main.SDKParams, false)
			}
			if main.HLS != "" {
				add(quality, "hls", main.HLS, main.SDKParams, false)
			}
		}
	}

	if len(candidates) == 0 {
		streamURL.Get("flv_pull_url").ForEach(func(key, value gjson.Result) bool {
			add(qualityFromPullKey(key.String()), "flv", value.String(), "", false)
			return true
		})
		streamURL.Get("hls_pull_url_map").ForEach(func(key, value gjson.Result) bool {
			add(qualityFromPullKey(key.String()), "hls", value.String(), "", false)
			return true
		})
		if hlsURL := streamURL.Get("hls_pull_url").String(); hlsURL != "" {
			add("origin", "hls", hlsURL, "", false)
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Rank != candidates[j].Rank {
			return candidates[i].Rank > candidates[j].Rank
		}
		if candidates[i].Format != candidates[j].Format {
			return candidates[i].Format == "flv"
		}
		return codecRank(candidates[i].Codec) < codecRank(candidates[j].Codec)
	})
	return candidates
}

func streamInfosFromState(state roomState) []*live.StreamUrlInfo {
	if len(state.Streams) == 0 {
		return nil
	}
	infos := make([]*live.StreamUrlInfo, 0, len(state.Streams))
	indices := make(map[string]int)
	for _, stream := range state.Streams {
		u := parseStreamURL(stream.URL)
		if u == nil {
			continue
		}
		key := stream.Quality + "/" + stream.Format
		attrs := map[string]string{
			"画质":          stream.Quality,
			"format_name": stream.Format,
			"index":       strconv.Itoa(indices[key]),
		}
		indices[key]++
		if stream.Codec != "" {
			attrs["codec"] = stream.Codec
		}
		name := stream.Name
		if name == "" {
			name = defaultQualityName(stream.Quality)
		}
		infos = append(infos, &live.StreamUrlInfo{
			Url:                       u,
			Name:                      name,
			Description:               name,
			Quality:                   stream.Quality,
			Format:                    stream.Format,
			Codec:                     stream.Codec,
			Width:                     stream.Width,
			Height:                    stream.Height,
			Bitrate:                   stream.Bitrate,
			FrameRate:                 stream.FPS,
			AttributesForStreamSelect: attrs,
		})
	}
	return infos
}

func qualityRank(quality string) int {
	if rank, ok := qualityRanks[quality]; ok {
		return rank
	}
	return 0
}

func defaultQualityName(quality string) string {
	if name, ok := defaultQualityNames[quality]; ok {
		return name
	}
	return quality
}

func qualityFromPullKey(key string) string {
	switch strings.ToUpper(strings.TrimSpace(key)) {
	case "FULL_HD1", "FULL_HD2":
		return "origin"
	case "HD1", "HD2":
		return "hd"
	case "SD1":
		return "sd"
	case "SD2", "LD1":
		return "ld"
	default:
		lower := strings.ToLower(strings.TrimSpace(key))
		if _, ok := qualityRanks[lower]; ok {
			return lower
		}
		return "origin"
	}
}

func codecRank(codec string) int {
	switch codec {
	case "h264":
		return 0
	case "h265":
		return 1
	default:
		return 2
	}
}

func normalizeCodec(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "264", "avc", "h264":
		return "h264"
	case "265", "hevc", "h265":
		return "h265"
	default:
		return ""
	}
}

func parseStreamURL(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	return u
}

func parseStreamResolution(resolution string) (int, int) {
	widthStr, heightStr, ok := strings.Cut(strings.TrimSpace(resolution), "x")
	if !ok {
		return 0, 0
	}
	width, widthErr := strconv.ParseUint(widthStr, 10, 31)
	height, heightErr := strconv.ParseUint(heightStr, 10, 31)
	if widthErr != nil || heightErr != nil || width == 0 || height == 0 {
		return 0, 0
	}
	return int(width), int(height)
}

func sanitizePrompt(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = strings.Join(strings.Fields(raw), " ")
	runes := []rune(raw)
	if len(runes) > 120 {
		runes = runes[:120]
	}
	return string(runes)
}
