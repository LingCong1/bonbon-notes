package ai

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"go.uber.org/zap"
	"golang.org/x/net/http/httpguts"

	"tangzhi/internal/logx"
)

// cfgMu 串行配置文件的读写和存量密钥的取用，不进 service 的 saveMu。网络等待在锁外。
var cfgMu sync.Mutex

// Config 是一条已保存的配置，也是 models.json 里的一项。密钥不在里面，HasKey 只说明凭据库里有没有。
type Config struct {
	ID       string `json:"id"`
	Preset   string `json:"preset"`
	Protocol string `json:"protocol"`
	// 预设配置也存地址：这是用户当时确认授权的地址，以后版本改了预设地址，存量配置不跟着走。
	BaseURL         string            `json:"baseUrl"`
	Model           string            `json:"model"`
	Thinking        string            `json:"thinking"`        // 当前选用的等级值，留空不发送
	ThinkingOptions []string          `json:"thinkingOptions"` // 用户配置的候选等级值，按输入顺序去重
	ThinkingField   string            `json:"thinkingField"`   // 留空按协议默认
	Headers         map[string]string `json:"headers"`
	Body            map[string]any    `json:"body"`
	HasKey          bool              `json:"hasKey"`
}

// State 是页面看到的整份状态。Rev 是这份状态读到的原始字节的摘要，保存时原样带回：
// 磁盘上的内容变了，或别的保存先到了，对不上就是 6003。文件不存在时为空。
type State struct {
	Presets []Preset `json:"presets"`
	Configs []Config `json:"configs"`
	Rev     string   `json:"rev"`
}

// SaveInput 是一次保存，ID 为空是新增。Headers / Body 是扩展配置的字符串对，键为空的行丢弃。
// Key 只在这次调用里经手，不进文件和返回值。
type SaveInput struct {
	Rev             string   `json:"rev"`
	ID              string   `json:"id"`
	Preset          string   `json:"preset"`
	BaseURL         string   `json:"baseUrl"` // 只有自定义预设用它
	Model           string   `json:"model"`
	Thinking        string   `json:"thinking"`
	ThinkingOptions []string `json:"thinkingOptions"`
	ThinkingField   string   `json:"thinkingField"`
	Headers         []Pair   `json:"headers"`
	Body            []Pair   `json:"body"`
	Key             string   `json:"key"`
}

// normalizeThinkingOptions 去掉空白项、按首次出现去重并保留输入顺序；结果不是 nil，存盘写 []。
func normalizeThinkingOptions(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, raw := range values {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func findPreset(id string) (Preset, bool) {
	if i := slices.IndexFunc(presets, func(p Preset) bool { return p.ID == id }); i >= 0 {
		return presets[i], true
	}
	return Preset{}, false
}

// LoadConfig 读整份状态。文件缺失或损坏都是空列表；读失败返回错误。
func LoadConfig(appData string) (State, error) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	snap, err := read(appData)
	return snap.state, err
}

// SaveConfig 保存一条配置，成功返回整份状态。文件和凭据库没有事务，靠顺序保证：
//  1. 新增或换了目标（预设、地址）必须带密钥（6011），回环地址除外；一律换新的 id，旧密钥不给新地址用。
//     目标不变：id 不变；带密钥就直接覆盖同名的密钥，不读旧密钥，不带就沿用。
//  2. 先写密钥，失败则文件不动。
//  3. 再写文件；失败时新 id 的删掉刚写的密钥。同 id 覆盖的密钥不恢复，文件不动。
//  4. 文件写成功后才删旧 id 的密钥。
func SaveConfig(appData string, in SaveInput) (State, error) {
	p, known := findPreset(in.Preset)
	base, baseErr := normalizeBaseURL(p.BaseURL)
	if p.BaseURL == "" {
		// 自定义预设的地址由用户填。
		base, baseErr = normalizeBaseURL(in.BaseURL)
	}
	in.Model, in.Thinking, in.ThinkingField = strings.TrimSpace(in.Model), strings.TrimSpace(in.Thinking), strings.TrimSpace(in.ThinkingField)
	in.ThinkingOptions = normalizeThinkingOptions(in.ThinkingOptions)
	in.Key = strings.TrimSpace(in.Key)
	if !known || baseErr != nil || !modelID.MatchString(in.Model) ||
		in.Key != "" && (!httpguts.ValidHeaderFieldValue(in.Key) || len(in.Key) > mygo.MaxSecretSize) {
		return State{}, ErrConfigInvalid
	}
	extra := Extra{Headers: in.Headers, Body: in.Body}
	next := Config{
		Preset: p.ID, Protocol: p.Protocol, BaseURL: base, Model: in.Model,
		Thinking: in.Thinking, ThinkingOptions: in.ThinkingOptions, ThinkingField: in.ThinkingField,
		Headers: extra.headerObject(), Body: extra.bodyObject(),
	}

	cfgMu.Lock()
	defer cfgMu.Unlock()

	snap, err := read(appData)
	if err != nil {
		return State{}, err
	}
	if snap.state.Rev != in.Rev {
		return State{}, ErrConfigChanged
	}
	old := -1
	if in.ID != "" {
		if old = slices.IndexFunc(snap.state.Configs, func(c Config) bool { return c.ID == in.ID }); old < 0 {
			return State{}, ErrConfigChanged
		}
	}
	oldHasKey := old >= 0 && snap.state.Configs[old].HasKey
	next.ID, next.HasKey = in.ID, oldHasKey
	switched := old < 0 || snap.state.Configs[old].Preset != next.Preset || snap.state.Configs[old].BaseURL != next.BaseURL
	if switched {
		if in.Key == "" && !loopback(next.BaseURL) {
			return State{}, ErrKeyRequired
		}
		// 新增或换了目标一律换新 id：旧密钥不跟过去，回环地址可以不带密钥。
		next.ID, next.HasKey = rand.Text(), false
	}
	if in.Key != "" {
		// 同一个目标换密钥就直接覆盖同名的密钥，不读旧密钥：旧密钥读不出来也挡不住替换。
		if err := storeKey(next.ID, in.Key); err != nil {
			return State{}, err
		}
		next.HasKey = true
	}
	configs := slices.Clone(snap.state.Configs)
	if old < 0 {
		configs = append(configs, next)
	} else {
		configs[old] = next
	}
	data, err := json.Marshal(file{Version: fileVersion, Configs: configs})
	if err == nil {
		err = writeFile(appData, snap, data)
	}
	if err != nil {
		if in.Key != "" && !(next.ID == in.ID && oldHasKey) {
			// 文件没动，刚写的密钥没人引用：新 id，或这个 id 原来没有密钥。同 id 直接覆盖的不删。
			dropOrphan(next.ID)
		}
		// 新建时目标已经被别人建出来，和基线不符是一回事。
		if errors.Is(err, ErrConfigChanged) || errors.Is(err, fs.ErrExist) {
			return State{}, ErrConfigChanged
		}
		return State{}, fmt.Errorf("%w: %w", ErrConfigWrite, err)
	}
	if old >= 0 && next.ID != in.ID {
		// 保存已经成功，旧密钥删不掉只记日志。
		dropOrphan(in.ID)
	}
	return State{Presets: Presets(), Configs: configs, Rev: revOf(data)}, nil
}

// RemoveConfig 移除一条配置：先写文件，再删密钥。删密钥失败返回错误，但配置已经移除，页面照常刷新列表。
func RemoveConfig(appData, id string) (State, error) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	snap, err := read(appData)
	if err != nil {
		return State{}, err
	}
	configs := slices.DeleteFunc(slices.Clone(snap.state.Configs), func(c Config) bool { return c.ID == id })
	if len(configs) == len(snap.state.Configs) {
		return State{}, ErrConfigChanged
	}
	data, err := json.Marshal(file{Version: fileVersion, Configs: configs})
	if err == nil {
		err = writeFile(appData, snap, data)
	}
	if err != nil {
		// 落位前发现文件被改过或删了，页面要按「被别处改过」重新读取。
		if errors.Is(err, ErrConfigChanged) {
			return State{}, ErrConfigChanged
		}
		return State{}, fmt.Errorf("%w: %w", ErrConfigWrite, err)
	}
	return State{Presets: Presets(), Configs: configs, Rev: revOf(data)}, dropKey(id)
}

// dropOrphan 删掉没人引用的密钥；删不掉只记日志，不影响已经做完的操作。
func dropOrphan(id string) {
	if err := dropKey(id); err != nil {
		logx.For(logx.AI).Error("AISecret", zap.String("id", id), logx.SysCode(err))
	}
}

// loopback 报告地址是不是本机。Ollama、LM Studio 这类本地服务不需要密钥。
func loopback(base string) bool {
	u, err := url.Parse(base)
	return err == nil && isLoopback(u.Hostname())
}
