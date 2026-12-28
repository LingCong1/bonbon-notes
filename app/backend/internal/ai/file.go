package ai

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"tangzhi/internal/atomic"
	"tangzhi/internal/logx"
)

const fileVersion = 1

// idShape 是配置 id 的形状；它会成为凭据条目名的一部分。
var idShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func configPath(appData string) string { return filepath.Join(appData, "models.json") }

// file 是 models.json 的形状。
type file struct {
	Version int      `json:"version"`
	Configs []Config `json:"configs"`
}

// validate 整份核对版本和每条配置的形状。一条不对就整份按未配置处理，不让半份配置配着错的密钥用。
func (f *file) validate() error {
	if f.Version != fileVersion {
		return errors.New("ai: unsupported models.json version")
	}
	if f.Configs == nil {
		f.Configs = []Config{}
	}
	ids := make(map[string]bool, len(f.Configs))
	for i := range f.Configs {
		c := &f.Configs[i]
		p, known := findPreset(c.Preset)
		base, err := normalizeBaseURL(c.BaseURL)
		switch {
		case !known || c.Protocol != p.Protocol:
			return errors.New("ai: unknown preset or protocol")
		case err != nil || base != c.BaseURL:
			return errors.New("ai: invalid address")
		case !idShape.MatchString(c.ID) || ids[c.ID]:
			return errors.New("ai: invalid or duplicate id")
		case !modelID.MatchString(c.Model):
			return errors.New("ai: invalid model")
		}
		ids[c.ID] = true
		// 读时缺省的扩展配置按空对象，旧配置缺候选等级按空列表。
		if c.Headers == nil {
			c.Headers = map[string]string{}
		}
		if c.Body == nil {
			c.Body = map[string]any{}
		}
		if c.ThinkingOptions == nil {
			c.ThinkingOptions = []string{}
		}
	}
	return nil
}

// snapshot 是锁内读到的一份文件：raw 是原始字节，文件不存在为 nil；corrupt 说明它已按未配置处理。
type snapshot struct {
	state   State
	raw     []byte
	corrupt bool
}

// read 读文件，调用方持 cfgMu。不存在是未配置，不建文件；IO 读失败返回错误，不当成未配置，
// 也不让后面的保存盖掉它。坏文件按未配置处理，原文件不动，记一条 WARN。
func read(appData string) (snapshot, error) {
	raw, err := os.ReadFile(configPath(appData))
	if errors.Is(err, fs.ErrNotExist) {
		return snapshot{state: emptyState()}, nil
	}
	if err != nil {
		return snapshot{}, fmt.Errorf("%w: %w", ErrConfigRead, err)
	}
	snap := snapshot{raw: raw, state: emptyState()}
	snap.state.Rev = revOf(raw)
	var f file
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	bad := decoder.Decode(&f)
	if bad == nil {
		bad = f.validate()
	}
	if bad == nil && !json.Valid(raw) {
		// 解码器只读第一个值，后面还拖着东西也是坏文件。
		bad = errors.New("ai: trailing data after models.json")
	}
	if bad != nil {
		logx.For(logx.AI).Warn("AIConfigLoad", logx.SysCode(bad))
		snap.corrupt = true
		return snap, nil
	}
	snap.state.Configs = f.Configs
	return snap, nil
}

func emptyState() State { return State{Presets: Presets(), Configs: []Config{}} }

// revOf 是原始字节的摘要，页面把它原样带回当基线。
func revOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// writeFile 落盘。文件不存在就新建；坏文件先无覆盖改名到第一个空闲的 .bak，改名失败就中止；
// 好文件落位前再读一次，和读到时的字节不一样就不替换。
func writeFile(appData string, snap snapshot, data []byte) error {
	path := configPath(appData)
	if err := os.MkdirAll(appData, 0o755); err != nil {
		return err
	}
	if snap.raw == nil {
		_, err := atomic.WriteNew(path, data)
		return err
	}
	if snap.corrupt {
		if err := backupCorrupt(path); err != nil {
			return err
		}
		_, err := atomic.WriteNew(path, data)
		return err
	}
	_, err := atomic.WriteIf(path, data, func() error {
		latest, err := os.ReadFile(path)
		// 读不出来也没法确认它还是读到的那份，一样算被改过。
		if err != nil || !bytes.Equal(latest, snap.raw) {
			return ErrConfigChanged
		}
		return nil
	})
	return err
}

// backupCorrupt 把坏文件无覆盖地改名到第一个空闲的 .bak，旧备份保持原样。
// boot.backupCorruptConfig 没导出，这里照着写。
func backupCorrupt(path string) error {
	for i := range 100 {
		dst := path + ".bak"
		if i > 0 {
			dst = fmt.Sprintf("%s.%d", dst, i)
		}
		err := atomic.PlaceNew(path, dst)
		if err == nil {
			return nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return errors.New("ai: no unused backup name")
}
