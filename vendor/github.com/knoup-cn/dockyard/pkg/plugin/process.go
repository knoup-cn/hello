package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	maxStderrBytes    = 64 << 10
	processCloseGrace = 2 * time.Second
)

// ProcessOptions 控制插件子进程的数据目录与客户端流量限制。
type ProcessOptions struct {
	// DataDir 是插件独立数据目录的绝对路径；为空时使用 DefaultDataRoot()/<plugin-id>。
	DataDir string
	// MaxMessageBytes 是 stdio 单行消息大小上限；<=0 使用默认值。
	MaxMessageBytes int
	// MaxPending 是并发 pending 请求上限；<=0 使用默认值。
	MaxPending int
}

// DefaultDataRoot 返回宿主为插件数据准备的根目录：
// 优先环境变量 DOCKYARD_DATA_DIR，否则 ~/.dockyard/data。
func DefaultDataRoot() (string, error) {
	if env := strings.TrimSpace(os.Getenv("DOCKYARD_DATA_DIR")); env != "" {
		return filepath.Abs(env)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".dockyard", "data"), nil
}

// PluginDataDir 返回指定插件的默认独立数据目录（尚未创建）。
func PluginDataDir(id string) (string, error) {
	root, err := DefaultDataRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, id), nil
}

type safeBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.limit - b.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			b.buf.Write(p[:remaining])
			b.truncated = true
		} else {
			b.buf.Write(p)
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.buf.String()
	if b.truncated {
		s += "\n... (stderr truncated)"
	}
	return s
}

// Process 表示一个以子进程方式运行、通过 stdio JSON-RPC 通信的插件。
type Process struct {
	cmd     *exec.Cmd
	client  *Client
	stdin   io.WriteCloser
	stderr  *safeBuffer
	dataDir string
	started time.Time

	waitCh    chan error
	exited    chan struct{}
	closeOnce sync.Once
	closeErr  error
}

// Terminate 强制结束插件进程树并回收通信资源。
func (p *Process) Terminate() error {
	if !p.Exited() {
		if err := terminateCommand(p.cmd); err != nil && !p.Exited() {
			return err
		}
	}
	return p.Close()
}

// StartProcess 按清单中的 runtime 配置启动插件子进程。
// 子进程使用插件目录作为工作目录；目录通过环境变量 DOCKYARD_PLUGIN_DIR 传入，
// 插件 ID 通过 DOCKYARD_PLUGIN_ID 传入，独立数据目录通过 DOCKYARD_PLUGIN_DATA_DIR 传入。
func StartProcess(m *Manifest, pluginDir string) (*Process, error) {
	return StartProcessWithOptions(m, pluginDir, ProcessOptions{})
}

// StartProcessWithOptions 与 StartProcess 类似，可指定数据目录与流量控制上限。
func StartProcessWithOptions(m *Manifest, pluginDir string, opts ProcessOptions) (*Process, error) {
	if m == nil {
		return nil, fmt.Errorf("start plugin: manifest is nil")
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dir, err := PluginDataDir(m.ID)
		if err != nil {
			return nil, fmt.Errorf("start plugin %q: resolve data dir: %w", m.ID, err)
		}
		dataDir = dir
	}
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("start plugin %q: prepare data dir %s: %w", m.ID, dataDir, err)
	}

	if pluginDir != "" {
		var err error
		pluginDir, err = filepath.Abs(pluginDir)
		if err != nil {
			return nil, err
		}
	}
	command := resolveCommand(m.Runtime.Command, pluginDir)
	cmd := exec.Command(command, m.Runtime.Args...)
	if pluginDir != "" {
		cmd.Dir = pluginDir
	}
	configureCommand(cmd)
	env := os.Environ()
	for k, v := range m.Runtime.Env {
		env = append(env, k+"="+v)
	}
	env = append(env,
		"DOCKYARD_PLUGIN_ID="+m.ID,
		"DOCKYARD_PLUGIN_DIR="+pluginDir,
		"DOCKYARD_PLUGIN_DATA_DIR="+dataDir,
	)
	cmd.Env = env

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("start plugin %q: stdin pipe: %w", m.ID, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("start plugin %q: stdout pipe: %w", m.ID, err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("start plugin %q: stderr pipe: %w", m.ID, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start plugin %q (%s): %w", m.ID, m.Runtime.Command, err)
	}

	p := &Process{
		cmd:     cmd,
		stdin:   stdin,
		stderr:  &safeBuffer{limit: maxStderrBytes},
		dataDir: dataDir,
		started: time.Now(),
		waitCh:  make(chan error, 1),
		exited:  make(chan struct{}),
	}
	go func() {
		_, _ = io.Copy(p.stderr, stderrPipe)
	}()
	go func() {
		p.waitCh <- cmd.Wait()
		close(p.exited)
	}()
	p.client = NewClientWithOptions(stdout, stdin, ClientOptions{
		MaxMessageBytes: opts.MaxMessageBytes,
		MaxPending:      opts.MaxPending,
	})
	return p, nil
}

// resolveCommand 在 runtime.command 为相对路径且插件目录下存在同名可执行文件时，
// 解析为插件目录内的绝对路径（便于分发包把插件二进制放在插件目录中）；否则保持原样。
func resolveCommand(command, pluginDir string) string {
	if command == "" || filepath.IsAbs(command) || pluginDir == "" {
		return command
	}
	candidate := filepath.Join(pluginDir, command)
	if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
		return candidate
	}
	return command
}

// Call 调用插件方法；传输层失败时会附带插件 stderr 输出便于排查。
func (p *Process) Call(ctx context.Context, method string, params any, result any) error {
	return p.CallWithOptions(ctx, method, params, result, CallOptions{})
}

// CallWithOptions 与 Call 类似，可启用流式增量通知。
func (p *Process) CallWithOptions(ctx context.Context, method string, params any, result any, opts CallOptions) error {
	err := p.client.CallWithOptions(ctx, method, params, result, opts)
	if err == nil {
		return nil
	}
	var rpcErr *Error
	if errors.As(err, &rpcErr) {
		return err
	}
	if stderr := strings.TrimSpace(p.stderr.String()); stderr != "" {
		return fmt.Errorf("%w (plugin stderr: %s)", err, stderr)
	}
	return err
}

// OnNotification 设置该进程的全局通知处理器。
func (p *Process) OnNotification(h func(method string, params json.RawMessage)) {
	p.client.SetNotificationHandler(h)
}

// PID 返回子进程 PID；未启动时返回 0。
func (p *Process) PID() int {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// StartedAt 返回子进程启动时间。
func (p *Process) StartedAt() time.Time {
	if p == nil {
		return time.Time{}
	}
	return p.started
}

// DataDir 返回宿主为该插件准备的独立数据目录。
func (p *Process) DataDir() string {
	if p == nil {
		return ""
	}
	return p.dataDir
}

// Exited 返回子进程是否已经退出。
func (p *Process) Exited() bool {
	select {
	case <-p.exited:
		return true
	default:
		return false
	}
}

// Stderr 返回已捕获的插件标准错误输出（有上限）。
func (p *Process) Stderr() string {
	return p.stderr.String()
}

// Close 关闭插件 stdin 并等待退出，超时后强制杀死进程。
func (p *Process) Close() error {
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()
		var waitErr error
		select {
		case waitErr = <-p.waitCh:
		case <-time.After(processCloseGrace):
			_ = p.cmd.Process.Kill()
			waitErr = <-p.waitCh
		}
		_ = p.client.Close()
		var exitErr *exec.ExitError
		if waitErr != nil && !errors.As(waitErr, &exitErr) {
			p.closeErr = waitErr
		}
	})
	return p.closeErr
}
