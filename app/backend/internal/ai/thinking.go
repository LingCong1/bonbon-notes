package ai

import (
	"iter"
	"maps"
	"slices"
)

// thinkingField 是等级写进请求体的位置；留空按协议默认。
func (r Request) thinkingField() string {
	if r.ThinkingField != "" {
		return r.ThinkingField
	}
	return defaultThinkingField(r.Protocol)
}

// defaultThinkingField 是各协议默认的等级字段名，点号表示嵌套。
func defaultThinkingField(protocol string) string {
	if protocol == ProtocolAnthropic {
		return "output_config.effort"
	}
	return "reasoning_effort"
}

// sorted 按键的顺序遍历，让同一份配置发出的请求形状可复现。
func sorted[M ~map[string]V, V any](m M) iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if !yield(k, m[k]) {
				return
			}
		}
	}
}

// jsonSets 先铺扩展配置的请求体字段，再写思考等级：同一位置以思考等级为准。
// 两个 SDK 的选项类型不同，set 由各协议文件传入自己的 WithJSONSet。
func jsonSets[O any](set func(path string, value any) O, body map[string]any, field, level string) []O {
	opts := make([]O, 0, len(body)+1)
	for k, v := range sorted(body) {
		opts = append(opts, set(k, v))
	}
	if level != "" {
		opts = append(opts, set(field, level))
	}
	return opts
}
