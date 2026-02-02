package slug

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CalculateSlugForTime 基于时间戳计算市场 slug
//
// 算法: timestamp = floor(unixTime / stepSeconds) * stepSeconds
//
//	slug = prefix + timestamp
//
// 示例:
//
//	prefix = "btc-updown-15m-"
//	stepSeconds = 900 (15分钟)
//	now = 2024-01-17 10:23:45 (Unix: 1705490625)
//	timestamp = floor(1705490625 / 900) * 900 = 1705490400
//	slug = "btc-updown-15m-1705490400"
//
// 参数:
//   - prefix: slug 前缀 (如 "btc-updown-15m-")
//   - unixTime: Unix 时间戳 (秒)
//   - stepSeconds: 市场间隔 (秒)
//
// 返回:
//   - 计算出的 slug
func CalculateSlugForTime(prefix string, unixTime int64, stepSeconds int64) string {
	if stepSeconds <= 0 {
		stepSeconds = 900 // 默认 15 分钟
	}
	timestamp := (unixTime / stepSeconds) * stepSeconds
	return fmt.Sprintf("%s%d", prefix, timestamp)
}

// CalculateCurrentSlug 计算当前时间对应的市场 slug
//
// 参数:
//   - prefix: slug 前缀 (如 "btc-updown-15m-")
//   - stepSeconds: 市场间隔 (秒)
//
// 返回:
//   - 当前市场的 slug
func CalculateCurrentSlug(prefix string, stepSeconds int64) string {
	return CalculateSlugForTime(prefix, time.Now().Unix(), stepSeconds)
}

// CalculateNextSlug 计算下一个市场的 slug
//
// 参数:
//   - currentSlug: 当前市场 slug
//   - stepSeconds: 市场间隔 (秒)
//
// 返回:
//   - 下一个市场的 slug
//   - 错误信息
func CalculateNextSlug(currentSlug string, stepSeconds int64) (string, error) {
	epoch, prefix, err := ParseSlugEpoch(currentSlug)
	if err != nil {
		return "", err
	}
	if stepSeconds <= 0 {
		stepSeconds = 900
	}
	return fmt.Sprintf("%s%d", prefix, epoch+stepSeconds), nil
}

// ParseSlugEpoch 从市场 slug 中提取 epoch 时间戳和前缀
//
// 示例: "btc-updown-15m-1768747500" -> (1768747500, "btc-updown-15m-", nil)
//
// 参数:
//   - slug: 市场 slug
//
// 返回:
//   - epoch: Unix 时间戳
//   - prefix: slug 前缀
//   - error: 错误信息
func ParseSlugEpoch(slug string) (int64, string, error) {
	if slug == "" {
		return 0, "", fmt.Errorf("slug is empty")
	}

	idx := strings.LastIndex(slug, "-")
	if idx <= 0 || idx == len(slug)-1 {
		return 0, "", fmt.Errorf("invalid slug format: %s", slug)
	}

	prefix := slug[:idx+1]
	suffix := slug[idx+1:]

	epoch, err := strconv.ParseInt(suffix, 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("invalid epoch in slug: %s", slug)
	}

	return epoch, prefix, nil
}
