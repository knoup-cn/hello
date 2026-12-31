# Hello Example · Dockyard 插件模板

Dockyard 的最小独立示例应用，也是新插件的起点：提供 `hello.greet`、`hello.echo` 两个业务 RPC 和一个内嵌 UI 页面。遵循 [Dockyard plugin skill](https://github.com/knoup-cn/dockyard/blob/main/skills/dockyard-plugin/SKILL.md)，通过 stdio JSON-RPC 与宿主通信，UI 资源经 `ui.info` / `ui.read` 提供并由宿主代理到 iframe，插件进程不监听网络端口。

## 结构

- `main.go`：注册 `hello.greet`、`hello.echo`，内嵌 `ui/` 并挂载 UI 桥接脚本；参数使用 `plugin.DecodeParams` 校验。
- `main_test.go`：问候、回显、非法参数和 UI 资源越界测试。
- `plugin.json`：应用清单，声明方法、权限和 `ui.views`，以及当前宿主会呈现的 `sidebar` / `command-palette` 贡献。
- `ui/index.html`：零依赖静态页面，使用 `window.dockyard.ready` 和 `window.dockyard.call`。
- `scripts/package.py`：默认交叉编译 6 个平台，生成带版本号的安装 ZIP 与 `SHA256SUMS`，并清理旧 ZIP。
- `scripts/smoke.py`：启动真实子进程验证 stdio 协议、并发、UI 资源和退出。
- `scripts/preview.py`：启动本地预览宿主，用隔离 iframe 调试页面和桥接。
- `vendor/github.com/knoup-cn/dockyard/`：随源码携带的 Dockyard `v0.3.0` SDK（`pkg/plugin`、`pkg/uibridge`）；构建无需访问私有仓库或相邻 Dockyard 目录。

模块路径为 `github.com/knoup-cn/hello`，使用 Go 1.24。

## RPC

| 方法 | 参数 / 返回 |
| --- | --- |
| `rpc.ping` | 无参数，返回 `{"pong":true}` |
| `hello.greet` | `{"name":"Dockyard"}`，返回 `{"message":"Hello, Dockyard!"}`；名字为空或缺失时使用 `world`，参数不是对象时返回 `-32602` |
| `hello.echo` | 任意 JSON 参数，返回 `{"echo":<原参数>}` |
| `ui.info` | 返回 `{"protocol":"dockyard-ui/1","entry":"index.html"}` |
| `ui.read` | `{"path":"index.html"}`，返回 base64 编码的资源内容；越界路径返回 `-32004` |

## 构建与检查

需要 Go 1.24+、Python 3。

```bash
go build ./...
go vet ./...
go test -race ./...
python3 scripts/smoke.py
```

## 打包并安装到 Dockyard

```bash
python3 scripts/package.py
```

默认生成 6 个平台安装包和校验文件：

```text
dist/hello-0.1.0-linux-amd64.zip
dist/hello-0.1.0-linux-arm64.zip
dist/hello-0.1.0-windows-amd64.zip
dist/hello-0.1.0-windows-arm64.zip
dist/hello-0.1.0-darwin-amd64.zip
dist/hello-0.1.0-darwin-arm64.zip
dist/SHA256SUMS
```

只生成单个平台时传 `--os` 和 `--arch`，例如 `python3 scripts/package.py --os linux --arch amd64`。可用 `cd dist && sha256sum -c SHA256SUMS` 校验。

安装步骤：

1. 在 Dockyard 首页点击“安装应用”，选择对应平台的 `dist/hello-0.1.0-<os>-<arch>.zip`；在 WSL 中运行 Dockyard 时选择 Linux 包。
2. 核对应用信息并确认安装，然后从应用列表打开 Hello。
3. 页面首次调用 `hello.greet` 或 `hello.echo` 时，Dockyard 会弹出插件级授权确认；批准后同一会话内不再询问，拒绝会返回 `-32001`。清单中的 `permissions` 用于安装展示，不是细粒度开关。
4. `Ctrl+K` 的“快捷命令”中应出现 `Hello: 发送问候`，执行后展示调用结果。

Windows / macOS 包为交叉编译产物，需要时在对应系统实机验证。

## 本地预览与调试

```bash
python3 scripts/preview.py
# 打开 http://127.0.0.1:4173
```

预览脚本启动真实插件进程，用与宿主相同的 `dockyard:init`、协议和 token 校验连接 iframe，并代理 `ui.read` 与 RPC。它只用于检查页面和桥接交互，不执行 Dockyard 的权限确认弹窗、文件对话框或剪贴板转发；这些宿主能力需安装到 Dockyard 后验证。

也可以直接把插件安装到 Dockyard，查看宿主状态栏、错误提示和权限确认流程。修改 UI 后需重新运行 `python3 scripts/package.py`（或先在预览中检查，再打包）。

## 验证桥接与权限

- 预览页点击两个按钮，确认 `hello.greet` 返回问候文本、`hello.echo` 回显 JSON。
- 安装到 Dockyard 后首次调用应出现授权确认；拒绝后页面显示错误，重新调用并批准后成功。
- 在 Dockyard 中打开 Hello 后，检查 `Ctrl+K` 快捷命令入口和“重新加载”行为。
- `python3 scripts/smoke.py` 验证真实 stdio 进程、并发 ID、UI 资源越界和 EOF 退出。

## 改造成自己的插件

1. 修改 `plugin.json` 的 `id`、`name`、`runtime.command` 和权限/能力声明。
2. 修改 `go.mod` 模块路径（不再是 `github.com/knoup-cn/hello`），替换业务 RPC 和 `ui/` 页面。
3. 如需保存列表数据，使用 `github.com/knoup-cn/dockyard/pkg/pluginstore`；保持业务校验在插件内。
4. 更新 `main_test.go`、`scripts/smoke.py` 和本 README，再重新生成安装包。
5. 对外发布时按 Dockyard packaging 文档准备 GitHub Release，文件名保持 `-<os>-<arch>.zip` 结尾。
