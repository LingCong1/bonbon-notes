package service

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo"
	"tangzhi/internal/ai/completion"
)

func completionResources(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Skip("no caller path")
	}
	dir := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "extensions", "local-ai", "dist")
	name := "local-ai"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if _, err := os.Stat(filepath.Join(dir, "local-ai", name)); err != nil {
		t.Skip("engine not built; run extensions/local-ai/build.cmd first")
	}
	return dir
}

func TestCompletionResetInvalidProfile(t *testing.T) {
	root := t.TempDir()
	s := startWith(t, root)
	gen := s.BootState().Data.(BootState).Gen
	path := filepath.Join(s.appData, "local-ai", completion.ID(root)+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"counts":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := NewCompletion(s)
	defer StopCompletion(c)
	if res := c.Configure(gen, "load"); res.OK || res.Code != 6102 {
		t.Fatalf("load invalid profile = %+v, want 6102", res)
	}
	res := c.Configure(gen, "reset")
	if !res.OK || res.Data != false {
		t.Fatalf("reset invalid profile = %+v, want disabled", res)
	}
	p, err := completion.Load(s.appData, root)
	if err != nil || p.Enabled || len(p.Counts) != 24 {
		t.Fatalf("profile after reset = %+v, %v", p, err)
	}
}

func TestCompletionEngineRoundTrip(t *testing.T) {
	resources := completionResources(t)
	old, _ := mygo.App.Path(mygo.PathResources)
	mygo.App.SetPath(mygo.PathResources, resources)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathResources, old) })
	root := t.TempDir()
	writeNote(t, root, "a.md", "线程是调度的单位。")
	writeNote(t, root, "b.md", "占位")
	s := startWith(t, root)
	gen := s.BootState().Data.(BootState).Gen
	var list ListData
	listRes := s.List()
	if data, ok := listRes.Data.(ListData); !listRes.OK || !ok {
		t.Fatalf("List() = %+v", listRes)
	} else {
		list = data
	}
	var mtime int64
	for _, n := range list.Notes {
		if n.Path == "a.md" {
			mtime = n.MTime
		}
	}
	if mtime == 0 {
		t.Fatal("a.md not listed")
	}
	c := NewCompletion(s)
	defer StopCompletion(c)
	if res := c.Configure(gen, "enable"); !res.OK || res.Data != true {
		t.Fatalf("enable = %+v", res)
	}
	if res := c.Sync(ReadNoteInput{Gen: gen, Path: "a.md", BaseMTime: mtime}); !res.OK || res.Data != true {
		t.Fatalf("sync = %+v", res)
	}
	res := c.Predict(CompletionInput{Gen: gen, Path: "b.md", Before: "线程是"})
	if !res.OK {
		t.Fatalf("predict = %+v", res)
	}
	sug, ok := res.Data.(completion.Suggestion)
	if !ok || sug.Text != "调度的单位" || !sug.Show || len(sug.Ticket) != 32 {
		t.Fatalf("prediction = %+v", res.Data)
	}
	if res := c.Feedback(gen, sug.Ticket, "accepted"); !res.OK {
		t.Fatalf("feedback = %+v", res)
	}
	p, err := completion.Load(s.appData, root)
	if err != nil || !p.Enabled || len(p.Counts) != 24 {
		t.Fatalf("saved profile = %+v, %v", p, err)
	}
	total := uint32(0)
	for _, pair := range p.Counts {
		total += pair[0] + pair[1]
	}
	if total != 1 {
		t.Fatalf("saved feedback total = %d, want 1", total)
	}
	if res := c.Configure(gen, "disable"); !res.OK || res.Data != false {
		t.Fatalf("disable = %+v", res)
	}
	if res := c.Predict(CompletionInput{Gen: gen, Path: "b.md", Before: "线程是"}); !res.OK || res.Data != nil {
		t.Fatalf("predict after disable = %+v, want disabled", res)
	}
}
