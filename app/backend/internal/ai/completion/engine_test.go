package completion

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// 依赖 npm run dev/build 先构建内置引擎；干净源码树只验证缺件路径，不伪造成功。
func engineResourceDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Skip("no caller path")
	}
	dir := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "..", "extensions", "local-ai", "dist"))
	name := "local-ai"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if _, err := os.Stat(filepath.Join(dir, "local-ai", name)); err != nil {
		t.Skip("engine not built; run extensions/local-ai/build.cmd first")
	}
	return dir
}

func TestEngineRoundTrip(t *testing.T) {
	e, err := Start(engineResourceDir(t), EmptyCounts())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Replace("a", "线程是调度的单位。"); err != nil {
		t.Fatal(err)
	}
	s, err := e.Predict(Input{Doc: "b", Before: "线程是"})
	if err != nil || s.Text != "调度的单位" || !s.Show || len(s.Ticket) != 32 {
		t.Fatalf("predict = %+v, %v", s, err)
	}
	counts, err := e.Feedback(s.Ticket, "accepted")
	if err != nil || !counts.valid() || counts[1][0] != 1 {
		t.Fatalf("feedback = %+v, %v", counts, err)
	}
	// 未展示的票不进入学习；重复结算也不叠加。
	if n, err := e.Feedback(s.Ticket, "accepted"); err != nil || !n.valid() || n[1][0] != 1 {
		t.Fatalf("duplicate feedback = %+v, %v", n, err)
	}
}
