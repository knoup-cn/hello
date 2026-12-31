package plugin

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
)

// ManifestFileName 是插件目录中清单文件的固定名称。
const ManifestFileName = "plugin.json"

// 支持的运行时类型。
const (
	RuntimeProcess = "process"
	// RuntimeWASM 预留，当前版本尚未实现。
	RuntimeWASM = "wasm"
)

// 推荐的基础权限名。权限采用可扩展的字符串命名空间，暂不强制白名单，
// 由宿主在安装/首次调用时向用户展示并做确认（后续阶段实现）。
const (
	PermNetworkConnect  = "network.connect"
	PermFilesystemRead  = "filesystem.read"
	PermFilesystemWrite = "filesystem.write"
	PermProcessExec     = "process.exec"
)

// UI 贡献类型（插件向宿主 UI 插槽提交的扩展点）。
// 当前宿主仅渲染 sidebar 与 command-palette；settings、status-bar、tab 为预留类型，暂不呈现。
const (
	UIContributionSidebar        = "sidebar"
	UIContributionCommandPalette = "command-palette"
	UIContributionSettings       = "settings"
	UIContributionStatusBar      = "status-bar"
	UIContributionTab            = "tab"
)

var (
	idPattern          = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)
	versionPattern     = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
	permissionPattern  = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z0-9]+)*$`)
	capabilityPattern  = regexp.MustCompile(`^[a-z][a-z0-9]*([._-][a-z0-9]+)*$`)
	methodNamePattern  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*([._-][A-Za-z0-9]+)*$`)
	maxManifestFileLen = 1 << 20 // 1 MiB
)

// Manifest 描述一个插件：身份、版本、运行时入口、能力、权限与 UI 声明。
type Manifest struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Version      string       `json:"version"`
	Description  string       `json:"description,omitempty"`
	Runtime      Runtime      `json:"runtime"`
	Capabilities []Capability `json:"capabilities,omitempty"`
	Permissions  []Permission `json:"permissions,omitempty"`
	UI           *UIManifest  `json:"ui,omitempty"`
}

// Runtime 描述插件的启动方式。当前仅支持 process（子进程 + stdio JSON-RPC）。
type Runtime struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// Capability 声明插件对外提供的一组能力以及对应的方法名。
type Capability struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Methods     []string `json:"methods,omitempty"`
}

// Permission 声明插件运行时需要的权限。
type Permission struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// UIManifest 描述插件自带的整页视图以及向宿主 UI 插槽提交的贡献。
type UIManifest struct {
	Views         []UIView         `json:"views,omitempty"`
	Contributions []UIContribution `json:"contributions,omitempty"`
}

// UIView 是插件自带的一个整页视图，资源由插件内嵌文件系统提供并经宿主代理读取。
type UIView struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Entry       string `json:"entry"`
	Icon        string `json:"icon,omitempty"`
}

// UIContribution 表示插件向宿主插槽提交的一项 UI 扩展。
// settings、status-bar 与 tab 为预留类型，当前宿主只校验清单，不会渲染。
//
// 字段按 type 校验：
//   - sidebar / settings / tab：必须提供 view；
//   - command-palette：必须提供 method（非 rpc.* 方法需在 capabilities 中声明）；
//   - status-bar：view 与 method 至少提供一个。
type UIContribution struct {
	Type        string          `json:"type"`
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Description string          `json:"description,omitempty"`
	View        string          `json:"view,omitempty"`
	Method      string          `json:"method,omitempty"`
	Params      json.RawMessage `json:"params,omitempty"`
	Icon        string          `json:"icon,omitempty"`
	Order       int             `json:"order,omitempty"`
}

// ParseManifest 解析 JSON 格式的清单并做结构校验。
func ParseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// LoadManifest 从文件加载并校验插件清单。
func LoadManifest(path string) (*Manifest, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat manifest %s: %w", path, err)
	}
	if info.Size() > int64(maxManifestFileLen) {
		return nil, fmt.Errorf("manifest %s is too large (%d bytes)", path, info.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read manifest %s: %w", path, err)
	}
	m, err := ParseManifest(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// Validate 校验清单字段的合法性。
func (m *Manifest) Validate() error {
	if m == nil {
		return fmt.Errorf("manifest is nil")
	}
	if m.ID == "" {
		return fmt.Errorf("manifest: id is required")
	}
	if len(m.ID) > 64 || !idPattern.MatchString(m.ID) {
		return fmt.Errorf("manifest: invalid id %q", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("manifest %s: name is required", m.ID)
	}
	if !versionPattern.MatchString(m.Version) {
		return fmt.Errorf("manifest %s: invalid version %q (want semver like 0.1.0)", m.ID, m.Version)
	}
	switch m.Runtime.Type {
	case RuntimeProcess:
		if strings.TrimSpace(m.Runtime.Command) == "" {
			return fmt.Errorf("manifest %s: runtime.command is required for process runtime", m.ID)
		}
	case RuntimeWASM:
		return fmt.Errorf("manifest %s: runtime type %q is not supported yet", m.ID, RuntimeWASM)
	case "":
		return fmt.Errorf("manifest %s: runtime.type is required", m.ID)
	default:
		return fmt.Errorf("manifest %s: unsupported runtime type %q", m.ID, m.Runtime.Type)
	}
	for k := range m.Runtime.Env {
		if strings.TrimSpace(k) == "" || strings.ContainsAny(k, "=\x00") {
			return fmt.Errorf("manifest %s: invalid runtime.env key %q", m.ID, k)
		}
	}

	seenCaps := make(map[string]struct{}, len(m.Capabilities))
	for i, c := range m.Capabilities {
		if !capabilityPattern.MatchString(c.Name) {
			return fmt.Errorf("manifest %s: capabilities[%d]: invalid name %q", m.ID, i, c.Name)
		}
		if _, dup := seenCaps[c.Name]; dup {
			return fmt.Errorf("manifest %s: duplicate capability %q", m.ID, c.Name)
		}
		seenCaps[c.Name] = struct{}{}
		for j, method := range c.Methods {
			if !methodNamePattern.MatchString(method) {
				return fmt.Errorf("manifest %s: capability %s methods[%d]: invalid method name %q", m.ID, c.Name, j, method)
			}
		}
	}

	seenPerms := make(map[string]struct{}, len(m.Permissions))
	for i, p := range m.Permissions {
		if !permissionPattern.MatchString(p.Name) {
			return fmt.Errorf("manifest %s: permissions[%d]: invalid name %q", m.ID, i, p.Name)
		}
		if _, dup := seenPerms[p.Name]; dup {
			return fmt.Errorf("manifest %s: duplicate permission %q", m.ID, p.Name)
		}
		seenPerms[p.Name] = struct{}{}
	}
	if err := m.validateUI(); err != nil {
		return err
	}
	return nil
}

func (m *Manifest) validateUI() error {
	if m.UI == nil {
		return nil
	}
	views := make(map[string]UIView, len(m.UI.Views))
	for i, v := range m.UI.Views {
		if !idPattern.MatchString(v.ID) {
			return fmt.Errorf("manifest %s: ui.views[%d]: invalid id %q", m.ID, i, v.ID)
		}
		if _, dup := views[v.ID]; dup {
			return fmt.Errorf("manifest %s: ui.views: duplicate id %q", m.ID, v.ID)
		}
		if strings.TrimSpace(v.Title) == "" {
			return fmt.Errorf("manifest %s: ui.views[%d]: title is required", m.ID, i)
		}
		if err := validateUIEntry(v.Entry); err != nil {
			return fmt.Errorf("manifest %s: ui.views[%d] (%s): %v", m.ID, i, v.ID, err)
		}
		views[v.ID] = v
	}

	seenContrib := make(map[string]struct{}, len(m.UI.Contributions))
	for i, c := range m.UI.Contributions {
		if !idPattern.MatchString(c.ID) {
			return fmt.Errorf("manifest %s: ui.contributions[%d]: invalid id %q", m.ID, i, c.ID)
		}
		if _, dup := seenContrib[c.ID]; dup {
			return fmt.Errorf("manifest %s: ui.contributions: duplicate id %q", m.ID, c.ID)
		}
		seenContrib[c.ID] = struct{}{}
		if strings.TrimSpace(c.Title) == "" {
			return fmt.Errorf("manifest %s: ui.contributions[%d] (%s): title is required", m.ID, i, c.ID)
		}
		if c.View != "" {
			if _, ok := views[c.View]; !ok {
				return fmt.Errorf("manifest %s: ui.contributions[%d] (%s): view %q not found", m.ID, i, c.ID, c.View)
			}
		}
		if c.Method != "" {
			if !methodNamePattern.MatchString(c.Method) {
				return fmt.Errorf("manifest %s: ui.contributions[%d] (%s): invalid method %q", m.ID, i, c.ID, c.Method)
			}
			if !strings.HasPrefix(c.Method, "rpc.") && !m.DeclaresMethod(c.Method) {
				return fmt.Errorf("manifest %s: ui.contributions[%d] (%s): method %q is not declared in capabilities", m.ID, i, c.ID, c.Method)
			}
		}
		switch c.Type {
		case UIContributionSidebar, UIContributionSettings, UIContributionTab:
			if c.View == "" {
				return fmt.Errorf("manifest %s: ui.contributions[%d] (%s): type %q requires view", m.ID, i, c.ID, c.Type)
			}
		case UIContributionCommandPalette:
			if c.Method == "" {
				return fmt.Errorf("manifest %s: ui.contributions[%d] (%s): type %q requires method", m.ID, i, c.ID, c.Type)
			}
		case UIContributionStatusBar:
			if c.View == "" && c.Method == "" {
				return fmt.Errorf("manifest %s: ui.contributions[%d] (%s): type %q requires view or method", m.ID, i, c.ID, c.Type)
			}
		case "":
			return fmt.Errorf("manifest %s: ui.contributions[%d] (%s): type is required", m.ID, i, c.ID)
		default:
			return fmt.Errorf("manifest %s: ui.contributions[%d] (%s): unsupported type %q", m.ID, i, c.ID, c.Type)
		}
	}
	return nil
}

func validateUIEntry(entry string) error {
	if strings.TrimSpace(entry) == "" {
		return fmt.Errorf("entry is required")
	}
	if strings.ContainsAny(entry, "\\?#") || strings.Contains(entry, "://") || strings.HasPrefix(entry, "/") {
		return fmt.Errorf("entry %q must be a clean relative path", entry)
	}
	clean := path.Clean(entry)
	if clean != entry || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("entry %q must be a clean relative path without ..", entry)
	}
	return nil
}

// View 按 id 查找插件视图。
func (m *Manifest) View(id string) (*UIView, bool) {
	if m == nil || m.UI == nil {
		return nil, false
	}
	for i := range m.UI.Views {
		if m.UI.Views[i].ID == id {
			return &m.UI.Views[i], true
		}
	}
	return nil, false
}

// HasPermission 判断清单是否声明了指定权限。
func (m *Manifest) HasPermission(name string) bool {
	if m == nil {
		return false
	}
	for _, p := range m.Permissions {
		if p.Name == name {
			return true
		}
	}
	return false
}

// DeclaresMethod 判断清单中的能力声明是否包含指定方法名。
func (m *Manifest) DeclaresMethod(method string) bool {
	if m == nil {
		return false
	}
	for _, c := range m.Capabilities {
		for _, mm := range c.Methods {
			if mm == method {
				return true
			}
		}
	}
	return false
}
