package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

type testFLVTag struct {
	tagType   byte
	timestamp uint32
	payload   []byte
}

func buildTestFLV(tags []testFLVTag) []byte {
	buf := bytes.NewBuffer([]byte{'F', 'L', 'V', 0x01, 0x05, 0, 0, 0, 9, 0, 0, 0, 0})
	for _, tag := range tags {
		length := len(tag.payload)
		header := make([]byte, 11)
		header[0] = tag.tagType
		header[1] = byte(length >> 16)
		header[2] = byte(length >> 8)
		header[3] = byte(length)
		header[4] = byte(tag.timestamp >> 16)
		header[5] = byte(tag.timestamp >> 8)
		header[6] = byte(tag.timestamp)
		header[7] = byte(tag.timestamp >> 24)
		buf.Write(header)
		buf.Write(tag.payload)
		trailer := make([]byte, 4)
		binary.BigEndian.PutUint32(trailer, uint32(11+length))
		buf.Write(trailer)
	}
	return buf.Bytes()
}

func parseTestFLV(t *testing.T, data []byte) []testFLVTag {
	t.Helper()
	if len(data) < 13 || !bytes.Equal(data[:4], flvSign) {
		t.Fatalf("输出不是有效 FLV: %x", data)
	}
	offset := 13
	tags := make([]testFLVTag, 0)
	for offset < len(data) {
		if offset+15 > len(data) {
			t.Fatalf("FLV 标签头被截断: %d", offset)
		}
		length := int(data[offset+1])<<16 | int(data[offset+2])<<8 | int(data[offset+3])
		end := offset + 11 + length + 4
		if end > len(data) {
			t.Fatalf("FLV 标签体被截断: offset=%d length=%d", offset, length)
		}
		timestamp := uint32(data[offset+4])<<16 | uint32(data[offset+5])<<8 | uint32(data[offset+6]) | uint32(data[offset+7])<<24
		tags = append(tags, testFLVTag{
			tagType:   data[offset],
			timestamp: timestamp,
			payload:   append([]byte(nil), data[offset+11:offset+11+length]...),
		})
		offset = end
	}
	return tags
}

func testAVCPayload(packetType byte, body []byte) []byte {
	payload := []byte{0x17, packetType, 0, 0, 0}
	return append(payload, body...)
}

func testAVCSequenceHeader(config []byte) []byte {
	return testAVCPayload(0, config)
}

func testAVCFrame(keyframe bool, body []byte) []byte {
	payload := testAVCPayload(1, body)
	if !keyframe {
		payload[0] = 0x27
	}
	return payload
}

func recordTestFLV(t *testing.T, data []byte, limit int64) ([]string, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/x-flv")
		_, _ = w.Write(data)
	}))
	t.Cleanup(server.Close)
	u, err := url.Parse(server.URL + "/live.flv")
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "out")
	return Record(context.Background(), Source{URL: u}, base, limit)
}

func TestParseStreamWritesFLV(t *testing.T) {
	stream := []byte{
		'F', 'L', 'V', 0x01, 0x05, 0x00, 0x00, 0x00, 0x09,
		0x00, 0x00, 0x00, 0x00,
		0x12, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00,
		0x00, 0x00, 0x00, 0x0c,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/x-flv")
		_, _ = w.Write(stream)
	}))
	defer server.Close()

	u, err := url.Parse(server.URL + "/live.flv")
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "out")
	paths, err := Record(context.Background(), Source{URL: u}, base, 1<<30)
	if err != nil {
		t.Fatalf("Record() error = %v", err)
	}
	if len(paths) != 1 || paths[0] != base+".flv" {
		t.Fatalf("paths = %v, want [%q]", paths, base+".flv")
	}
	got, err := os.ReadFile(base + ".flv")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got, []byte{'F', 'L', 'V', 0x01}) {
		t.Fatalf("output is not FLV: %x", got[:4])
	}
	if len(got) < 25 {
		t.Fatalf("output too short: %d", len(got))
	}
}

func TestRecordFLVIgnoresDuplicateAVCSequenceHeaders(t *testing.T) {
	config := []byte{0x01, 0x4d, 0x00, 0x28, 0xaa, 0xbb}
	keyframe := testAVCFrame(true, []byte("keyframe"))
	interframe := testAVCFrame(false, []byte("interframe"))
	stream := buildTestFLV([]testFLVTag{
		{tagType: scriptTag, payload: []byte("meta")},
		{tagType: audioTag, payload: []byte{0xaf, 0x00, 0x12, 0x10}},
		{tagType: videoTag, payload: testAVCSequenceHeader(config)},
		{tagType: audioTag, timestamp: 20, payload: []byte{0xaf, 0x01, 1, 2}},
		{tagType: videoTag, timestamp: 1000, payload: testAVCSequenceHeader(config)},
		{tagType: videoTag, timestamp: 1010, payload: keyframe},
		{tagType: videoTag, timestamp: 2000, payload: testAVCSequenceHeader(config)},
		{tagType: videoTag, timestamp: 2020, payload: interframe},
	})
	paths, err := recordTestFLV(t, stream, 1<<30)
	if err != nil {
		t.Fatalf("重复序列头不应导致录制失败: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("重复序列头不应切分文件: paths=%v", paths)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	got := parseTestFLV(t, data)
	wantTypes := []byte{scriptTag, audioTag, videoTag, audioTag, videoTag, videoTag}
	if len(got) != len(wantTypes) {
		t.Fatalf("输出标签数量 = %d, 期望 %d", len(got), len(wantTypes))
	}
	for index, wantType := range wantTypes {
		if got[index].tagType != wantType {
			t.Fatalf("第 %d 个标签类型 = %d, 期望 %d", index, got[index].tagType, wantType)
		}
	}
	if !bytes.Equal(got[2].payload, testAVCSequenceHeader(config)) {
		t.Fatalf("序列头内容异常: %x", got[2].payload)
	}
	if !bytes.Equal(got[4].payload, keyframe) || !bytes.Equal(got[5].payload, interframe) {
		t.Fatalf("视频帧未完整保留: %+v", got)
	}
}

func TestRecordFLVRotatesOnChangedAVCConfig(t *testing.T) {
	config1 := []byte{0x01, 0x4d, 0x00, 0x28, 0x11}
	config2 := []byte{0x01, 0x64, 0x00, 0x1f, 0x22}
	keyframe1 := testAVCFrame(true, []byte("keyframe-1"))
	interframe1 := testAVCFrame(false, []byte("interframe-1"))
	keyframe2 := testAVCFrame(true, []byte("keyframe-2"))
	interframe2 := testAVCFrame(false, []byte("interframe-2"))
	stream := buildTestFLV([]testFLVTag{
		{tagType: scriptTag, payload: []byte("meta")},
		{tagType: audioTag, payload: []byte{0xaf, 0x00, 0x12, 0x10}},
		{tagType: videoTag, payload: testAVCSequenceHeader(config1)},
		{tagType: videoTag, timestamp: 10, payload: keyframe1},
		{tagType: videoTag, timestamp: 20, payload: interframe1},
		{tagType: videoTag, timestamp: 1000, payload: testAVCSequenceHeader(config2)},
		{tagType: videoTag, timestamp: 1010, payload: keyframe2},
		{tagType: videoTag, timestamp: 1020, payload: interframe2},
	})
	paths, err := recordTestFLV(t, stream, 1<<30)
	if err != nil {
		t.Fatalf("配置变化应自动分片而不是报错: %v", err)
	}
	if len(paths) != 2 {
		t.Fatalf("配置变化应生成两个分片, 实际 %v", paths)
	}
	first, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	firstTags := parseTestFLV(t, first)
	if len(firstTags) != 5 || !bytes.Equal(firstTags[2].payload, testAVCSequenceHeader(config1)) ||
		!bytes.Equal(firstTags[3].payload, keyframe1) || !bytes.Equal(firstTags[4].payload, interframe1) {
		t.Fatalf("旧分片内容异常: %+v", firstTags)
	}
	secondTags := parseTestFLV(t, second)
	if len(secondTags) != 5 || secondTags[0].tagType != scriptTag ||
		secondTags[1].tagType != audioTag ||
		!bytes.Equal(secondTags[2].payload, testAVCSequenceHeader(config2)) ||
		!bytes.Equal(secondTags[3].payload, keyframe2) || !bytes.Equal(secondTags[4].payload, interframe2) {
		t.Fatalf("新分片内容异常: %+v", secondTags)
	}
}

func TestRecordFLVResetsPartWhenAVCConfigChangesBeforeVideoFrame(t *testing.T) {
	config1 := []byte{0x01, 0x4d, 0x00, 0x28, 0x11}
	config2 := []byte{0x01, 0x64, 0x00, 0x1f, 0x22}
	keyframe := testAVCFrame(true, []byte("keyframe"))
	interframe := testAVCFrame(false, []byte("interframe"))
	stream := buildTestFLV([]testFLVTag{
		{tagType: scriptTag, payload: []byte("meta")},
		{tagType: audioTag, payload: []byte{0xaf, 0x00, 0x12, 0x10}},
		{tagType: videoTag, payload: testAVCSequenceHeader(config1)},
		{tagType: audioTag, timestamp: 20, payload: []byte{0xaf, 0x01, 1, 2}},
		{tagType: videoTag, timestamp: 1000, payload: testAVCSequenceHeader(config2)},
		{tagType: videoTag, timestamp: 1010, payload: keyframe},
		{tagType: videoTag, timestamp: 1020, payload: interframe},
	})
	paths, err := recordTestFLV(t, stream, 1<<30)
	if err != nil {
		t.Fatalf("首个视频帧前配置变化不应报错: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("首个视频帧前配置变化不应留下无效分片: paths=%v", paths)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	got := parseTestFLV(t, data)
	if len(got) != 5 || got[0].tagType != scriptTag || got[1].tagType != audioTag ||
		!bytes.Equal(got[2].payload, testAVCSequenceHeader(config2)) ||
		!bytes.Equal(got[3].payload, keyframe) || !bytes.Equal(got[4].payload, interframe) {
		t.Fatalf("重写后的分片内容异常: %+v", got)
	}
}

func TestRecordFLVRotatesBySize(t *testing.T) {
	config := []byte{0x01, 0x4d, 0x00, 0x28, 0xaa}
	frame := func(index byte) []byte {
		body := bytes.Repeat([]byte{index}, 100)
		return testAVCFrame(index%2 == 1, body)
	}
	stream := buildTestFLV([]testFLVTag{
		{tagType: scriptTag, payload: []byte("meta-data?")},
		{tagType: audioTag, payload: []byte{0xaf, 0x00, 0x12, 0x10}},
		{tagType: videoTag, payload: testAVCSequenceHeader(config)},
		{tagType: videoTag, timestamp: 10, payload: frame(1)},
		{tagType: videoTag, timestamp: 20, payload: frame(2)},
		{tagType: videoTag, timestamp: 30, payload: frame(3)},
		{tagType: videoTag, timestamp: 40, payload: frame(4)},
	})
	paths, err := recordTestFLV(t, stream, 350)
	if err != nil {
		t.Fatalf("按大小分片失败: %v", err)
	}
	if len(paths) < 2 {
		t.Fatalf("应按大小切分多个文件: paths=%v", paths)
	}
	second, err := os.ReadFile(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	secondTags := parseTestFLV(t, second)
	if len(secondTags) < 4 || secondTags[0].tagType != scriptTag ||
		secondTags[1].tagType != audioTag ||
		!bytes.Equal(secondTags[2].payload, testAVCSequenceHeader(config)) {
		t.Fatalf("新分片未写入缓存头部: %+v", secondTags)
	}
}
