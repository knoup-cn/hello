package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

const (
	// MethodUIInfo 是宿主查询插件 UI 入口的保留方法。
	MethodUIInfo = "ui.info"
	// MethodUIRead 是宿主读取插件 UI 资源的保留方法。
	MethodUIRead = "ui.read"
	// UIProtocolVersion 是宿主 ↔ iframe 桥接协议版本。
	UIProtocolVersion = "dockyard-ui/1"
	// DefaultUIEntry 是目录请求时默认返回的入口文件。
	DefaultUIEntry = "index.html"
	// ErrCodeUINotFound 表示请求的 UI 资源不存在或路径非法（由 ui.read 返回）。
	ErrCodeUINotFound = -32004
)

// UIInfo 是 ui.info 的返回值：插件 UI 的入口描述（不再包含监听地址或令牌）。
type UIInfo struct {
	Protocol string `json:"protocol"`
	Entry    string `json:"entry"`
}

// UIReadParams 是 ui.read 的入参。
type UIReadParams struct {
	Path string `json:"path"`
}

// UIReadResult 是 ui.read 的返回值：资源内容以 base64 编码，由宿主解码后代理给 iframe。
type UIReadResult struct {
	Path          string `json:"path"`
	ContentType   string `json:"content_type"`
	ContentBase64 string `json:"content_base64"`
	Size          int    `json:"size"`
}

// UIEndpoint 表示挂载到插件进程上的 UI 文件系统；插件进程本身不监听任何网络端口。
type UIEndpoint struct {
	Info UIInfo

	fsys fs.FS
}

// AttachUI 将静态资源文件系统挂载到 JSON-RPC 服务端，并注册保留方法 ui.info 与 ui.read。
// 宿主通过这两个 RPC 获取资源并自行代理给 iframe；同一 Server 只能调用一次 AttachUI。
func (s *Server) AttachUI(fsys fs.FS) (*UIEndpoint, error) {
	if fsys == nil {
		return nil, fmt.Errorf("attach ui: nil filesystem")
	}
	if s.handler(MethodUIInfo) != nil || s.handler(MethodUIRead) != nil {
		return nil, fmt.Errorf("attach ui: ui already attached")
	}
	ep := &UIEndpoint{
		Info: UIInfo{Protocol: UIProtocolVersion, Entry: DefaultUIEntry},
		fsys: fsys,
	}
	s.Handle(MethodUIInfo, func(context.Context, json.RawMessage) (any, error) {
		return ep.Info, nil
	})
	s.Handle(MethodUIRead, func(_ context.Context, raw json.RawMessage) (any, error) {
		var params UIReadParams
		if trimmed := strings.TrimSpace(string(raw)); trimmed != "" && trimmed != "null" {
			if err := json.Unmarshal(raw, &params); err != nil {
				return nil, InvalidParamsf("invalid ui.read params: %v", err)
			}
		}
		return ep.read(params.Path)
	})
	return ep, nil
}

// Close 保留用于兼容原有的资源生命周期调用；文件系统挂载无需释放资源，可重复调用。
func (e *UIEndpoint) Close() error {
	return nil
}

// UINotFoundf 创建 UI 资源不存在的错误（-32004）。
func UINotFoundf(format string, args ...any) *Error {
	return Errorf(ErrCodeUINotFound, format, args...)
}

// IsUINotFound 判断错误是否为 UI 资源不存在/路径非法。
func IsUINotFound(err error) bool {
	var rpcErr *Error
	return errors.As(err, &rpcErr) && rpcErr.Code == ErrCodeUINotFound
}

// NormalizeUIPath 校验并规范化插件 UI 的相对资源路径。
// 空路径映射到 DefaultUIEntry；禁止绝对路径、反斜杠、百分号编码、查询/片段、空段与 .. 越界路径。
func NormalizeUIPath(raw string) (string, error) {
	if raw == "" {
		return DefaultUIEntry, nil
	}
	if strings.HasPrefix(raw, "/") || strings.ContainsAny(raw, "\\\x00?#%") {
		return "", UINotFoundf("ui asset not found: %q", raw)
	}
	if strings.HasSuffix(raw, "/") {
		raw += DefaultUIEntry
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", UINotFoundf("ui asset not found: %q", raw)
		}
	}
	if raw == "." || !fs.ValidPath(raw) {
		return "", UINotFoundf("ui asset not found: %q", raw)
	}
	return raw, nil
}

func (e *UIEndpoint) read(rawPath string) (UIReadResult, error) {
	name, err := NormalizeUIPath(rawPath)
	if err != nil {
		return UIReadResult{}, err
	}
	info, err := fs.Stat(e.fsys, name)
	if err != nil {
		return UIReadResult{}, UINotFoundf("ui asset not found: %s", rawPath)
	}
	if info.IsDir() {
		name = path.Join(name, DefaultUIEntry)
		info, err = fs.Stat(e.fsys, name)
		if err != nil || info.IsDir() {
			return UIReadResult{}, UINotFoundf("ui asset not found: %s", rawPath)
		}
	}
	data, err := fs.ReadFile(e.fsys, name)
	if err != nil {
		return UIReadResult{}, UINotFoundf("ui asset not found: %s", rawPath)
	}
	ctype := mime.TypeByExtension(path.Ext(name))
	if ctype == "" {
		ctype = http.DetectContentType(data)
	}
	return UIReadResult{
		Path:          name,
		ContentType:   ctype,
		ContentBase64: base64.StdEncoding.EncodeToString(data),
		Size:          len(data),
	}, nil
}
