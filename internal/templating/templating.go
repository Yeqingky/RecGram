// Package templating 提供文件名与描述模板的变量替换.
package templating

import (
	"regexp"
	"strconv"
	"time"
)

const (
	// DefaultFilenameTemplate 是默认文件名模板.
	DefaultFilenameTemplate = "[{四位年}-{月}-{日} {时}-{分}-{秒}][{主播名}][{房间名}]"
	// DefaultDescriptionTemplate 是默认发送描述模板.
	DefaultDescriptionTemplate = "{主播名} - {房间名}\n{文件名}"
)

var (
	tokenPattern     = regexp.MustCompile(`\{([^{}]+)\}`)
	customKeyPattern = regexp.MustCompile(`^[a-z]+$`)
)

// ValidCustomVariableKey 判断自定义变量名是否为小写字母.
func ValidCustomVariableKey(key string) bool {
	return customKeyPattern.MatchString(key)
}

// Render 替换模板中的 {变量名}, 未知变量保持原样.
func Render(input string, values map[string]string) string {
	return tokenPattern.ReplaceAllStringFunc(input, func(token string) string {
		key := token[1 : len(token)-1]
		if value, ok := values[key]; ok {
			return value
		}
		return token
	})
}

func baseVariables(now time.Time, platform, hostName, roomName string) map[string]string {
	return map[string]string{
		"主播名":  hostName,
		"房间名":  roomName,
		"平台":   platform,
		"四位年":  now.Format("2006"),
		"年":    now.Format("2006"),
		"月":    now.Format("01"),
		"日":    now.Format("02"),
		"日期-天": now.Format("2006-1-2"),
		"日期":   now.Format("2006-1-2"),
		"日期-秒": now.Format("2006-1-2 15:04:05"),
		"日期时间": now.Format("2006-1-2 15:04:05"),
		"时":    now.Format("15"),
		"分":    now.Format("04"),
		"秒":    now.Format("05"),
		"时间":   now.Format("15:04:05"),
		"时间戳":  strconv.FormatInt(now.Unix(), 10),
		"日期紧凑": now.Format("20060102"),
	}
}

func withCustom(base, custom map[string]string) map[string]string {
	for key, value := range custom {
		if ValidCustomVariableKey(key) {
			base[key] = value
		}
	}
	return base
}

// FilenameVariables 返回文件名模板可用变量.
func FilenameVariables(now time.Time, platform, hostName, roomName string, custom map[string]string) map[string]string {
	return withCustom(baseVariables(now, platform, hostName, roomName), custom)
}

// DescriptionVariables 返回发送描述模板可用变量.
func DescriptionVariables(now time.Time, platform, hostName, roomName, filename string, custom map[string]string) map[string]string {
	values := withCustom(baseVariables(now, platform, hostName, roomName), custom)
	values["文件名"] = filename
	return values
}
