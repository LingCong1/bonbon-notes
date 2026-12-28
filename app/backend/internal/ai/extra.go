package ai

import "encoding/json"

// Pair 是页面传来的一行扩展配置：键和值都是字符串，页面不做值转换。
type Pair struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Extra 是两组扩展配置：请求头原样是字符串，请求体字段的值按 JSON 解析。明文存放，不放密钥。
type Extra struct {
	Headers []Pair `json:"headers"`
	Body    []Pair `json:"body"`
}

// headerObject 把请求头转成对象：键为空的行丢弃，重复的键后者覆盖前者。
func (e Extra) headerObject() map[string]string {
	m := make(map[string]string, len(e.Headers))
	for _, p := range e.Headers {
		if p.Key != "" {
			m[p.Key] = p.Value
		}
	}
	return m
}

// bodyObject 把请求体字段转成对象：值按 JSON 解析，解析不了当字符串。
func (e Extra) bodyObject() map[string]any {
	m := make(map[string]any, len(e.Body))
	for _, p := range e.Body {
		if p.Key == "" {
			continue
		}
		var v any
		if json.Unmarshal([]byte(p.Value), &v) != nil {
			v = p.Value
		}
		m[p.Key] = v
	}
	return m
}
