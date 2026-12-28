package service

import (
	"errors"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo"

	"tangzhi/internal/ai/completion"
)

// Completion 是独立绑定的内置插件。锁只串行化该插件，不占用笔记写锁等待进程。
type Completion struct {
	svc     *Service
	mu      sync.Mutex
	closed  bool
	root    rootToken
	profile completion.Profile
	engine  *completion.Engine
	sources map[string]completionSource
	bytes   int
}

type completionSource struct {
	target ReadNoteInput
	digest string
	size   int
}

func NewCompletion(s *Service) *Completion { return &Completion{svc: s} }

func StopCompletion(c *Completion) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.stop()
}

func (c *Completion) stop() {
	c.engine.Close()
	c.engine = nil
	c.sources = nil
	c.bytes = 0
}

// 新会话先回收旧进程；迟到请求不得反向切换工作区。
func (c *Completion) valid(gen uint64) bool {
	tok := c.svc.captureRoot()
	if c.root != tok {
		c.stop()
		c.root = tok
		c.profile = completion.Profile{}
	}
	return !c.closed && tok.has && tok.gen == gen && gen != 0
}

// Configure 的 load 只恢复本库已确认的偏好，不因安装或启动自动开启。
func (c *Completion) Configure(gen uint64, action string) Result {
	return wrap("Completion.Configure", func() (any, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.valid(gen) {
			return false, nil
		}
		switch action {
		case "load", "enable", "disable", "reset":
		default:
			return nil, completion.ErrData
		}
		if c.profile.Version == 0 {
			profile, err := completion.Load(c.svc.appData, c.root.root)
			if err != nil && !(action == "reset" && errors.Is(err, completion.ErrInvalidProfile)) {
				return nil, err
			}
			c.profile = profile
		}
		enabled, counts := c.profile.Enabled, c.profile.Counts
		switch action {
		case "enable":
			enabled = true
		case "disable":
			enabled = false
		case "reset":
			counts = completion.EmptyCounts()
		}
		c.stop()
		if enabled {
			dir, err := mygo.App.Path(mygo.PathResources)
			if err != nil {
				return nil, completion.ErrEngine
			}
			engine, err := completion.Start(dir, counts)
			if err != nil {
				return nil, err
			}
			c.engine = engine
			c.sources = make(map[string]completionSource)
		}
		if !c.valid(gen) {
			return false, nil
		}
		if action != "load" {
			if err := c.profile.Save(enabled, counts); err != nil {
				c.stop()
				return nil, err
			}
		}
		return enabled, nil
	})
}

// 每次只处理一篇，前端按最近编辑排序并让出预测机会。0 版本只移除旧来源。
func (c *Completion) Sync(in ReadNoteInput) Result {
	return wrap("Completion.Sync", func() (any, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.valid(in.Gen) || c.engine == nil {
			return false, nil
		}
		id := completion.ID(in.Path)
		old, exists := c.sources[id]
		var body string
		if in.BaseMTime > 0 {
			n, err := c.svc.readCatalogNote(in)
			if err == nil && len(n.Body) <= 128<<10 && c.bytes-old.size+len(n.Body) <= 4<<20 && (exists || len(c.sources) < 256) {
				body = n.Body
			}
		}
		if !c.valid(in.Gen) {
			return false, nil
		}
		if body == "" && !exists {
			return false, nil
		}
		if err := c.engine.Replace(id, body); err != nil {
			c.stop()
			return nil, err
		}
		delete(c.sources, id)
		c.bytes -= old.size
		if body != "" {
			c.sources[id] = completionSource{in, completion.ID(body), len(body)}
			c.bytes += len(body)
		}
		return in.BaseMTime == 0 || body != "", nil
	})
}

type CompletionInput struct {
	Gen    uint64   `json:"gen"`
	Path   string   `json:"path"`
	Before string   `json:"before"`
	Local  []string `json:"local"`
}

func (c *Completion) Predict(in CompletionInput) Result {
	return wrap("Completion.Predict", func() (any, error) {
		// 用户已经继续输入或索引正在更新时，不堆积预测请求。
		if !c.mu.TryLock() {
			return nil, nil
		}
		defer c.mu.Unlock()
		if !c.valid(in.Gen) || c.engine == nil || len(in.Local) > 32 || utf8.RuneCountInString(in.Before) > 64 {
			return nil, nil
		}
		for _, line := range in.Local {
			if len(line) > 4096 {
				return nil, nil
			}
		}
		if _, _, err := c.svc.resolveNoteTarget(c.root, in.Gen, in.Path); err != nil {
			return nil, nil
		}
		doc := completion.ID(in.Path)
		result, err := c.engine.Predict(completion.Input{Doc: doc, Before: in.Before, Local: in.Local})
		if err != nil {
			c.stop()
			return nil, err
		}
		if result.Text == "" {
			return nil, nil
		}
		if result.Source != doc {
			source, ok := c.sources[result.Source]
			if !ok {
				return nil, nil
			}
			// 外部变化甚至同毫秒改写时，旧索引不能成为展示依据。
			n, err := c.svc.readCatalogNote(source.target)
			if err != nil || completion.ID(n.Body) != source.digest {
				return nil, nil
			}
		}
		if !c.valid(in.Gen) {
			return nil, nil
		}
		if _, _, err := c.svc.resolveNoteTarget(c.root, in.Gen, in.Path); err != nil {
			return nil, nil
		}
		return result, nil
	})
}

func (c *Completion) Feedback(gen uint64, ticket, action string) Result {
	return wrap("Completion.Feedback", func() (any, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.valid(gen) || c.engine == nil || len(ticket) != 32 {
			return nil, nil
		}
		if action != "accepted" && action != "rejected" && action != "undone" {
			return nil, nil
		}
		counts, err := c.engine.Feedback(ticket, action)
		if err != nil {
			c.stop()
			return nil, err
		}
		if !c.valid(gen) {
			return nil, nil
		}
		// 持久化失败即销毁未提交的新模型，下次启用从最后一次成功写入恢复。
		if err := c.profile.Save(c.profile.Enabled, counts); err != nil {
			c.stop()
			return nil, err
		}
		return nil, nil
	})
}
