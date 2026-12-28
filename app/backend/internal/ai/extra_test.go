package ai

import (
	"reflect"
	"testing"
)

func TestExtraObjects(t *testing.T) {
	e := Extra{
		Headers: []Pair{{Key: "X-A", Value: "1"}, {Key: "", Value: "dropped"}, {Key: "X-A", Value: "2"}, {Key: "X-B"}},
		Body: []Pair{
			{Key: "enable_thinking", Value: "false"},
			{Key: "top_k", Value: "40"},
			{Key: "x.nested", Value: `{"a":[1,2]}`},
			{Key: "note", Value: "not json"},
			{Key: "", Value: "dropped"},
			{Key: "top_k", Value: "41"},
		},
	}
	if got, want := e.headerObject(), map[string]string{"X-A": "2", "X-B": ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("headers: got %v, want %v", got, want)
	}
	want := map[string]any{
		"enable_thinking": false,
		"top_k":           float64(41),
		"x.nested":        map[string]any{"a": []any{float64(1), float64(2)}},
		"note":            "not json",
	}
	if got := e.bodyObject(); !reflect.DeepEqual(got, want) {
		t.Errorf("body: got %#v, want %#v", got, want)
	}
	var zero Extra
	if zero.headerObject() == nil || zero.bodyObject() == nil {
		t.Error("no rows must still give empty objects, so models.json writes {}")
	}
}
