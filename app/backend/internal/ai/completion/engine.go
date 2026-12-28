// Package completion 管理内置学习引擎；每次启用独占一个子进程，由宿主串行调用。
package completion

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrEngine = errors.New("completion: local engine unavailable")

type Input struct {
	Doc    string   `json:"doc"`
	Before string   `json:"before"`
	Local  []string `json:"local"`
}

type Suggestion struct {
	Text     string `json:"text"`
	Ticket   string `json:"ticket"`
	Show     bool   `json:"show"`
	Baseline bool   `json:"baseline"`
	Source   string `json:"source"`
}

type Engine struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
	seq    uint64
}

func Start(resources string, counts Counts) (*Engine, error) {
	if !filepath.IsAbs(resources) {
		return nil, ErrEngine
	}
	name := "local-ai"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(resources, "local-ai", name)
	cmd := exec.Command(bin)
	cmd.Dir = filepath.Dir(bin)
	hideConsole(cmd)
	// 不让子进程继承厂商环境配置和用户开发环境。
	for _, key := range []string{"SystemRoot", "TEMP", "TMP", "WINDIR"} {
		cmd.Env = append(cmd.Env, key+"="+os.Getenv(key))
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("%w: stdin: %w", ErrEngine, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, fmt.Errorf("%w: stdout: %w", ErrEngine, err)
	}
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: launch: %w", ErrEngine, err)
	}
	e := &Engine{cmd: cmd, stdin: stdin, reader: bufio.NewReaderSize(stdout, 16384)}
	var hello struct {
		Version int `json:"version"`
	}
	err = e.call("initialize", map[string]any{"version": 1, "counts": counts}, &hello, 10*time.Second)
	if err != nil || hello.Version != 1 {
		e.Close()
		return nil, errors.Join(ErrEngine, err)
	}
	return e, nil
}

// 超时直接终止本会话，解除读写两端阻塞；不复用可能错位的管道。
func (e *Engine) call(method string, params, out any, limit time.Duration) error {
	if e == nil || e.cmd == nil || e.stdin == nil || e.reader == nil {
		return ErrEngine
	}
	e.seq++
	done := make(chan struct{})
	process := e.cmd.Process
	timer := time.AfterFunc(limit, func() { defer close(done); process.Kill() })
	defer func() {
		if !timer.Stop() {
			<-done
		}
	}()
	if err := json.NewEncoder(e.stdin).Encode(map[string]any{"id": e.seq, "method": method, "params": params}); err != nil {
		return fmt.Errorf("%w: send: %w", ErrEngine, err)
	}
	line, err := e.reader.ReadSlice('\n')
	if err != nil {
		return fmt.Errorf("%w: receive: %w", ErrEngine, err)
	}
	var reply struct {
		ID     uint64          `json:"id"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(line, &reply) != nil || reply.ID != e.seq || len(reply.Result) == 0 || reply.Result[0] != '{' || json.Unmarshal(reply.Result, out) != nil {
		return ErrEngine
	}
	return nil
}

func (e *Engine) Replace(doc, body string) error {
	return e.call("corpus.replace", map[string]string{"doc": doc, "body": body}, &struct{}{}, 2*time.Second)
}

func (e *Engine) Predict(in Input) (Suggestion, error) {
	var out Suggestion
	if err := e.call("completion.predict", in, &out, time.Second); err != nil {
		return Suggestion{}, err
	}
	if out.Text != "" && (len(out.Ticket) != 32 || utf8.RuneCountInString(out.Text) > 16 || strings.IndexFunc(out.Text, unicode.IsControl) >= 0) {
		return Suggestion{}, ErrEngine
	}
	return out, nil
}

func (e *Engine) Feedback(ticket, action string) (Counts, error) {
	var reply struct {
		Counts Counts `json:"counts"`
	}
	err := e.call("completion.feedback", map[string]string{"ticket": ticket, "action": action}, &reply, time.Second)
	if !reply.Counts.valid() {
		return nil, ErrEngine
	}
	return reply.Counts, err
}

func (e *Engine) Close() {
	if e == nil || e.cmd == nil {
		return
	}
	// EOF 是正常停机信号，进程不响应才强制退出。故障退出也必须 Wait 回收。
	e.stdin.Close()
	process := e.cmd.Process
	timer := time.AfterFunc(500*time.Millisecond, func() { process.Kill() })
	e.cmd.Wait()
	timer.Stop()
	e.cmd = nil
}
