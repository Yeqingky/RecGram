package douyin

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func appendFlightPush(builder *strings.Builder, chunk string) {
	encoded, _ := json.Marshal(chunk)
	builder.WriteString(`<script>self.__pace_f.push([1,`)
	builder.Write(encoded)
	builder.WriteString(`])</script>`)
}

func testStreamPayload(quality, codec, flv, hls string, bitrate int, resolution string, fps float64) map[string]any {
	sdkParams, _ := json.Marshal(map[string]any{
		"VCodec":     codec,
		"vbitrate":   bitrate,
		"resolution": resolution,
		"fps":        fps,
	})
	main := map[string]any{
		"flv":        flv,
		"hls":        hls,
		"sdk_params": string(sdkParams),
	}
	return map[string]any{
		"common": map[string]any{"stream": "408917828869292858"},
		"data": map[string]any{
			quality: map[string]any{"main": main},
		},
	}
}

func TestParsePageState(t *testing.T) {
	roomInfo := map[string]any{
		"anchor": map[string]any{"nickname": "测试主播"},
		"room": map[string]any{
			"id_str":     "7723996972486511423",
			"status":     2,
			"status_str": "2",
			"title":      "测试直播间",
			"stream_url": map[string]any{
				"live_core_sdk_data": map[string]any{
					"pull_data": map[string]any{
						"options": map[string]any{
							"qualities": []any{
								map[string]any{
									"sdk_key":    "origin",
									"name":       "高清",
									"resolution": "1280x720",
									"v_bit_rate": 4000000,
									"fps":        29,
									"v_codec":    "264",
								},
								map[string]any{
									"sdk_key":    "ld",
									"name":       "标清",
									"resolution": "960x540",
									"v_bit_rate": 1000000,
									"fps":        25,
									"v_codec":    "264",
								},
							},
						},
					},
				},
			},
		},
	}
	state := map[string]any{
		"roomStore": map[string]any{"roomInfo": roomInfo},
		"detailExtra": map[string]any{
			"errorPrompts": "",
		},
	}
	stateJSON, _ := json.Marshal([]any{"$", "$L12", nil, map[string]any{"state": state}})
	stateChunk := "d:" + string(stateJSON)

	originH264FLV := testStreamPayload("origin", "h264",
		"http://pull-flv.example/origin_h264.flv?sign=1",
		"http://pull-hls.example/origin_h264.m3u8?sign=1",
		4000000, "1280x720", 29)
	originH265FLV := testStreamPayload("origin", "h265",
		"http://pull-flv.example/origin_h265.flv?sign=2",
		"http://pull-hls.example/origin_h265.m3u8?sign=2",
		1913856, "1280x720", 29)
	ldH264FLV := testStreamPayload("ld", "h264",
		"http://pull-flv.example/ld_h264.flv?sign=3",
		"http://pull-hls.example/ld_h264.m3u8?sign=3",
		1000000, "960x540", 25)
	audioOnly := testStreamPayload("ao", "h264",
		"http://pull-flv.example/audio.flv?only_audio=1",
		"",
		0, "", 0)

	var page strings.Builder
	page.WriteString("<html><body>")
	appendFlightPush(&page, stateChunk)
	for _, payload := range []map[string]any{originH264FLV, originH265FLV, originH264FLV, ldH264FLV, audioOnly} {
		raw, _ := json.Marshal(payload)
		appendFlightPush(&page, string(raw))
	}
	page.WriteString("</body></html>")

	stateResult, err := parsePageState([]byte(page.String()))
	if err != nil {
		t.Fatalf("解析页面失败: %v", err)
	}
	if !stateResult.Living {
		t.Fatal("应当识别为直播中")
	}
	if stateResult.HostName != "测试主播" || stateResult.RoomName != "测试直播间" {
		t.Fatalf("主播或标题错误: %+v", stateResult)
	}
	if len(stateResult.Streams) != 7 {
		t.Fatalf("流数量应为 7, 实际为 %d", len(stateResult.Streams))
	}
	first := stateResult.Streams[0]
	if first.Quality != "origin" || first.Format != "flv" || first.Codec != "h264" {
		t.Fatalf("第一条流应为 origin/flv/h264, 实际为 %+v", first)
	}
	if first.Name != "高清" || first.Width != 1280 || first.Height != 720 || first.Bitrate != 4000 || first.FPS != 29 {
		t.Fatalf("第一条流元数据错误: %+v", first)
	}
	last := stateResult.Streams[len(stateResult.Streams)-1]
	if last.Quality != "ao" || last.Format != "flv" {
		t.Fatalf("最后一条流应为 ao/flv, 实际为 %+v", last)
	}
	infos := streamInfosFromState(stateResult)
	if len(infos) != 7 {
		t.Fatalf("StreamUrlInfo 数量应为 7, 实际为 %d", len(infos))
	}
	if infos[0].AttributesForStreamSelect["画质"] != "origin" ||
		infos[0].AttributesForStreamSelect["format_name"] != "flv" ||
		infos[0].AttributesForStreamSelect["codec"] != "h264" {
		t.Fatalf("第一条流属性错误: %+v", infos[0].AttributesForStreamSelect)
	}
}

func TestParseRoomEnterBody(t *testing.T) {
	streamData := map[string]any{
		"common": map[string]any{"stream": "408917828869292858"},
		"data": map[string]any{
			"origin": map[string]any{
				"main": map[string]any{
					"flv":        "http://pull-flv.example/origin.flv?sign=1",
					"hls":        "http://pull-hls.example/origin.m3u8?sign=1",
					"sdk_params": `{"VCodec":"h264","vbitrate":4000000,"resolution":"1280x720","fps":29}`,
				},
			},
		},
	}
	streamDataJSON, _ := json.Marshal(streamData)
	response := map[string]any{
		"status_code": 0,
		"data": map[string]any{
			"user": map[string]any{"nickname": "API主播"},
			"data": []any{
				map[string]any{
					"id_str":     "7723996972486511423",
					"status":     2,
					"status_str": "2",
					"title":      "API直播间",
					"stream_url": map[string]any{
						"live_core_sdk_data": map[string]any{
							"pull_data": map[string]any{
								"options": map[string]any{
									"qualities": []any{
										map[string]any{
											"sdk_key":    "origin",
											"name":       "高清",
											"resolution": "1280x720",
											"v_bit_rate": 4000000,
											"fps":        29,
											"v_codec":    "264",
										},
									},
								},
								"stream_data": string(streamDataJSON),
							},
						},
					},
				},
			},
		},
	}
	raw, _ := json.Marshal(response)
	state, err := parseRoomEnterBody(raw)
	if err != nil {
		t.Fatalf("解析接口响应失败: %v", err)
	}
	if !state.Living || state.HostName != "API主播" || state.RoomName != "API直播间" {
		t.Fatalf("直播间信息错误: %+v", state)
	}
	if len(state.Streams) != 2 {
		t.Fatalf("流数量应为 2, 实际为 %d", len(state.Streams))
	}
	if state.Streams[0].Quality != "origin" || state.Streams[0].Format != "flv" || state.Streams[0].Codec != "h264" {
		t.Fatalf("第一条流错误: %+v", state.Streams[0])
	}
}

func TestParseRoomEnterBodyOfflineAndError(t *testing.T) {
	offline := map[string]any{
		"status_code": 0,
		"data": map[string]any{
			"user": map[string]any{"nickname": "账号已注销"},
			"data": []any{
				map[string]any{
					"id_str":     "1",
					"status":     4,
					"status_str": "4",
					"title":      "离线直播间",
					"stream_url": map[string]any{},
				},
			},
		},
	}
	raw, _ := json.Marshal(offline)
	state, err := parseRoomEnterBody(raw)
	if err != nil {
		t.Fatalf("解析离线房间失败: %v", err)
	}
	if state.Living || state.HostName != "账号已注销" || state.RoomName != "离线直播间" {
		t.Fatalf("离线房间信息错误: %+v", state)
	}
	if len(state.Streams) != 0 {
		t.Fatalf("离线房间不应有流: %+v", state.Streams)
	}

	ended := map[string]any{"status_code": 30003, "data": map[string]any{"user": map[string]any{"nickname": "已下播主播"}}}
	raw, _ = json.Marshal(ended)
	state, err = parseRoomEnterBody(raw)
	if err != nil {
		t.Fatalf("解析已结束房间失败: %v", err)
	}
	if state.Living || state.HostName != "已下播主播" {
		t.Fatalf("已结束房间信息错误: %+v", state)
	}

	failed := map[string]any{"status_code": 4003099, "data": map[string]any{"prompts": "仅会员可观看"}}
	raw, _ = json.Marshal(failed)
	if _, err := parseRoomEnterBody(raw); err == nil || !strings.Contains(err.Error(), "4003099") {
		t.Fatalf("应返回状态码错误, 实际为 %v", err)
	}
}

func TestBuildStreamCandidatesFallbackToPullURLs(t *testing.T) {
	streamURL := map[string]any{
		"flv_pull_url": map[string]any{
			"FULL_HD1": "http://pull-flv.example/hd.flv",
			"SD1":      "http://pull-flv.example/sd.flv",
		},
		"hls_pull_url_map": map[string]any{
			"FULL_HD1": "http://pull-hls.example/hd.m3u8",
		},
	}
	raw, _ := json.Marshal(streamURL)
	room := map[string]any{
		"id_str":     "1",
		"status":     2,
		"status_str": "2",
		"title":      "测试",
		"stream_url": json.RawMessage(raw),
	}
	roomJSON, _ := json.Marshal(room)
	response := []byte(fmt.Sprintf(`{"status_code":0,"data":{"user":{"nickname":"测试主播"},"data":[%s]}}`, roomJSON))
	state, err := parseRoomEnterBody(response)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(state.Streams) != 3 {
		t.Fatalf("回退流数量应为 3, 实际为 %d", len(state.Streams))
	}
	if state.Streams[0].Format != "flv" || state.Streams[0].Quality != "origin" {
		t.Fatalf("第一条流应为 origin/flv, 实际为 %+v", state.Streams[0])
	}
	seenHLS := false
	for _, stream := range state.Streams {
		if stream.Format == "hls" {
			seenHLS = true
		}
	}
	if !seenHLS {
		t.Fatal("应包含 HLS 回退流")
	}
}

func TestWebRIDFromURL(t *testing.T) {
	cases := map[string]string{
		"https://live.douyin.com/530317004500":             "530317004500",
		"https://live.douyin.com/530317004500?foo=bar":     "530317004500",
		"https://live.douyin.com/?live_web_rid=1234567890": "1234567890",
		"https://live.douyin.com/":                         "",
		"https://v.douyin.com/AbCdEf/":                     "",
	}
	for raw, expected := range cases {
		parsed, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("解析 URL 失败: %v", err)
		}
		if actual := webRIDFromURL(parsed); actual != expected {
			t.Errorf("webRIDFromURL(%q) = %q, 期望 %q", raw, actual, expected)
		}
	}
}
