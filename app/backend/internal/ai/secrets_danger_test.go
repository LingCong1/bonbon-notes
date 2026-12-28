//go:build danger

package ai

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

// 用真实的系统凭据库走一遍写入、读回、删除，并用 cmdkey 核对条目名是 <应用标识>/ai-model-<id>。
// 会真的动凭据管理器：只建自己的条目，结束时删掉。
// 运行（服务名和 mygo dev 一致）：
//
//	go test -tags danger -ldflags "-X github.com/egoist/mygo.packageIdentifier=app.tangzhi.desktop.dev" ./internal/ai -run TestRealSecretStore -v
func TestRealSecretStore(t *testing.T) {
	id := "danger" + strings.ToLower(rand.Text())
	key := keyPrefix + id
	t.Cleanup(func() { _ = secretDelete(key) })

	if err := storeKey(id, "sk-test"); err != nil {
		t.Fatalf("store: %v", err)
	}
	listed, err := exec.Command("cmdkey", "/list").Output()
	if err != nil {
		t.Skipf("cmdkey /list: %v", err)
	}
	// cmdkey 的输出是本地代码页，只核对和打印 ASCII 的目标名。
	shown := false
	for _, line := range bytes.Split(listed, []byte("\n")) {
		if bytes.Contains(line, []byte("/"+key)) {
			shown = true
			t.Logf("cmdkey /list: %s", strings.TrimSpace(string(line)))
		}
	}
	if !shown {
		t.Errorf("cmdkey /list does not show %s", key)
	}

	got, err := loadKey(id)
	if err != nil || got != "sk-test" {
		t.Errorf("load: got %q, %v", got, err)
	}
	if err := dropKey(id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := loadKey(id); !errors.Is(err, ErrKeyRequired) {
		t.Errorf("after delete: got %v, want %v", err, ErrKeyRequired)
	}
	if listed, _ := exec.Command("cmdkey", "/list").Output(); strings.Contains(string(listed), "/"+key) {
		t.Errorf("cmdkey /list still shows %s", key)
	}
}
