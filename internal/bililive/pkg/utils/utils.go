// 本文件中的辅助函数裁剪自 bililive-go 的 src/pkg/utils (GPL-3.0).
package utils

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"html"
	"math/rand"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Yeqingky/RecGram/internal/bililive/live"
)

// StringFilter 表示字符串过滤器.
type StringFilter interface {
	Do(string) string
}

// StringFilterFunc 将函数适配为 StringFilter.
type StringFilterFunc func(string) string

// Do 执行过滤.
func (f StringFilterFunc) Do(s string) string {
	return f(s)
}

// StringFilterChain 依次执行多个过滤器.
type StringFilterChain struct {
	filters []StringFilter
}

// NewStringFilterChain 创建过滤器链.
func NewStringFilterChain(filter ...StringFilter) *StringFilterChain {
	return &StringFilterChain{filters: filter}
}

// Do 执行过滤链.
func (c *StringFilterChain) Do(str string) string {
	for _, f := range c.filters {
		str = f.Do(str)
	}
	return str
}

// ParseString 使用过滤器链处理字符串.
func ParseString(str string, filter ...StringFilter) string {
	return NewStringFilterChain(filter...).Do(str)
}

// ParseUnicode 将字符串中的 \uXXXX 转义还原为 Unicode 字符.
var ParseUnicode = StringFilterFunc(func(str string) string {
	var buf bytes.Buffer
	for i := 0; i < len(str); {
		if str[i] == '\\' && i+5 < len(str) && str[i+1] == 'u' {
			if value, err := strconv.ParseInt(str[i+2:i+6], 16, 32); err == nil {
				fmt.Fprintf(&buf, "%c", value)
				i += 6
				continue
			}
		}
		buf.WriteByte(str[i])
		i++
	}
	return buf.String()
})

// ReplaceIllegalChar 替换文件名非法字符.
var ReplaceIllegalChar = StringFilterFunc(func(str string) string {
	reg := regexp.MustCompile(`[\/\\\:\*\?\"\<\>\|]|[\.\s]+$`)
	for reg.MatchString(str) {
		str = reg.ReplaceAllString(str, "_")
	}
	return str
})

// UnescapeHTMLEntity 解码 HTML 实体.
var UnescapeHTMLEntity = StringFilterFunc(html.UnescapeString)

// RemoveSymbolOtherChar 替换其他符号字符.
var RemoveSymbolOtherChar = StringFilterFunc(func(str string) string {
	reg := regexp.MustCompile(`\p{So}`)
	for reg.MatchString(str) {
		str = reg.ReplaceAllString(str, "_")
	}
	return str
})

// CreateDefaultClient 创建直播信息请求使用的 HTTP 客户端.
func CreateDefaultClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Second}
}

// CreateConnCounterClient 创建兼容调试模式的 HTTP 客户端.
func CreateConnCounterClient() (*http.Client, error) {
	return CreateDefaultClient(), nil
}

// GetMd5String 计算字符串 MD5.
func GetMd5String(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

var (
	lowercaseRunes = []rune("abcdefghijklmnopqrstuvwxyz")
	uppercaseRunes = []rune("ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	lettersRunes   = append(lowercaseRunes, uppercaseRunes...)
	digitsRunes    = []rune("0123456789")
	allRunes       = append(lettersRunes, digitsRunes...)
)

// GenRandomName 生成指定长度的随机名称.
func GenRandomName(n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]rune, n)
	b[0] = lowercaseRunes[rand.Intn(len(lowercaseRunes))]
	for i := 1; i < n; i++ {
		b[i] = allRunes[rand.Intn(len(allRunes))]
	}
	return string(b)
}

// Match1 返回正则表达式第一个捕获组.
func Match1(re, str string) string {
	reg, err := regexp.Compile(re)
	if err != nil {
		return ""
	}
	match := reg.FindStringSubmatch(str)
	if len(match) < 2 {
		return ""
	}
	return match[1]
}

// GenUrls 将字符串解析为 URL 列表.
func GenUrls(strs ...string) ([]*url.URL, error) {
	urls := make([]*url.URL, 0, len(strs))
	for _, raw := range strs {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			return nil, err
		}
		urls = append(urls, u)
	}
	return urls, nil
}

// GenUrlInfos 将 URL 列表包装为流信息列表.
func GenUrlInfos(urls []*url.URL, headersForDownloader map[string]string) []*live.StreamUrlInfo {
	infos := make([]*live.StreamUrlInfo, 0, len(urls))
	for _, u := range urls {
		infos = append(infos, &live.StreamUrlInfo{
			Url:                  u,
			HeadersForDownloader: headersForDownloader,
		})
	}
	return infos
}
