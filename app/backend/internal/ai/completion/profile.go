package completion

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"tangzhi/internal/atomic"
)

var (
	ErrData           = errors.New("completion: profile unavailable")
	ErrInvalidProfile = fmt.Errorf("%w: invalid content", ErrData)
)

type Counts [][]uint32

func (c Counts) valid() bool {
	if len(c) != 24 {
		return false
	}
	for _, pair := range c {
		if len(pair) != 2 {
			return false
		}
	}
	return true
}
func EmptyCounts() Counts {
	counts := make(Counts, 24)
	for i := range counts {
		counts[i] = []uint32{0, 0}
	}
	return counts
}

type Profile struct {
	Version  int    `json:"version"`
	Enabled  bool   `json:"enabled"`
	Counts   Counts `json:"counts"`
	path     string
	baseline []byte
}

func ID(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

// 模型和开关同一文件，正文、路径、临时候选均不落盘。
func Load(appData, root string) (Profile, error) {
	p := Profile{path: filepath.Join(appData, "local-ai", ID(root)+".json")}
	data, err := os.ReadFile(p.path)
	if errors.Is(err, fs.ErrNotExist) {
		p.Version = 1
		p.Counts = EmptyCounts()
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("%w: read: %w", ErrData, err)
	}
	var stored struct {
		Version int    `json:"version"`
		Enabled bool   `json:"enabled"`
		Counts  Counts `json:"counts"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if !json.Valid(data) || decoder.Decode(&stored) != nil || stored.Version != 1 || !stored.Counts.valid() {
		// 保留损坏文件的基线，用户明确重置时仍可核对未被外部改写后再替换。
		p.Version = 1
		p.Counts = EmptyCounts()
		p.baseline = data
		return p, ErrInvalidProfile
	}
	p.Version = 1
	p.Enabled = stored.Enabled
	p.Counts = stored.Counts
	p.baseline = data
	return p, nil
}

func (p *Profile) Save(enabled bool, counts Counts) error {
	if !counts.valid() {
		return ErrData
	}
	next := *p
	next.Enabled = enabled
	next.Counts = counts
	data, err := json.Marshal(next)
	if err != nil {
		return fmt.Errorf("%w: encode: %w", ErrData, err)
	}
	if p.baseline == nil {
		if err = os.MkdirAll(filepath.Dir(p.path), 0700); err == nil {
			_, err = atomic.WriteNew(p.path, data)
		}
	} else {
		_, err = atomic.WriteIf(p.path, data, func() error {
			now, readErr := os.ReadFile(p.path)
			if readErr != nil {
				return readErr
			}
			if !bytes.Equal(now, p.baseline) {
				return ErrData
			}
			return nil
		})
	}
	if err != nil {
		return fmt.Errorf("%w: save: %w", ErrData, err)
	}
	next.baseline = data
	*p = next
	return nil
}
