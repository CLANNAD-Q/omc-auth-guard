# 凭证卫士（omc-auth-guard）

CLIProxyAPI / Oh My CPA 管理插件。扫描认证目录里被 CPA 当成账号加载、实际不是凭证的文件（隐藏 `.json` 状态文件、缺少 `type` 字段的 JSON、含 `.json` 的子目录），提供隔离、恢复、永久删除与忽略，避免 OAuth 管理页出现 `Unknown` / `module` 噪声。

## 构建

需要 Go 1.24+ 和支持 cgo 的 C 编译器（部署目标为 Linux，产物为 `.so`）：

```sh
CGO_ENABLED=1 go build -tags cshared -buildmode=c-shared -o omc-auth-guard.so .
```

ABI 入口：`cliproxy_plugin_init`、`guardCall`、`guardFree`、`guardShutdown`；版本字段固定为 `abi_version = 1`，单次 RPC 上限 8 MiB。

## 目录解析

认证目录（`auth-dir`）按以下顺序确定：

1. 环境变量 `OMC_AUTH_GUARD_AUTH_DIR`
2. 宿主机进程 `-config` / `--config` 参数指向的配置文件（读取 `/proc/self/cmdline`），其次 `./config.yaml` 中的顶层 `auth-dir:` 或 `oauth:` 段下的 `auth-dir:`（支持块标量写法）
3. `~/.cli-proxy-api`

数据目录（隔离区与忽略状态）按以下顺序确定，且必须位于认证目录之外：

1. 环境变量 `OMC_AUTH_GUARD_DATA_DIR`
2. `./plugins/omc-auth-guard`
3. `$XDG_CONFIG_HOME/omc-auth-guard`（或平台用户配置目录）
4. 系统临时目录下的 `omc-auth-guard`

隔离目录落在认证目录内会被拒绝（否则 CPA 会把隔离副本再次扫成账号）。

## 判定规则

| 类型 | 条件 | 可隔离 |
| --- | --- | --- |
| 有效凭证 | 顶层 JSON 对象且 `type` 为非空字符串 | —（永不标记） |
| `hidden_state` | 以 `.` 开头的 `.json`，且无有效 `type` | 是 |
| `no_type` | 其余无有效 `type` 的 `.json`（含非 JSON 文本） | 是 |
| `nested_dir` | 子目录中递归包含 `.json` | 否，仅提示；若被凭证引用会额外标注 |

符号链接跳过，大于 4 MiB 或不可读的文件不判定、不标记；子目录统计上限为 5000 个 `.json`、深度 16。

## 管理接口

前缀 `/v0/management/plugins/omc-auth-guard`：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/scan` | 扫描认证目录并返回发现项、数据目录、隔离数量 |
| GET | `/isolated` | 列出隔离区条目 |
| POST | `/isolate` | `{"ids":[...],"confirm":true}` 移出认证目录（单次最多 200 个） |
| POST | `/restore` | `{"id":"<隔离编号>"}` 恢复，拒绝覆盖同名文件 |
| POST | `/purge` | `{"id":"<隔离编号>","confirm":true}` 永久删除 |
| POST | `/ignore` | `{"ids":[...],"ignore":true|false}` 持久化忽略列表 |

界面资源位于 `/v0/resource/plugins/omc-auth-guard/ui`（`index.html`、`app.js`、`style.css`、`mark.svg`）。

## 测试

```sh
go vet ./...
go test ./... -count=1
```

c-shared 构建需在具备 gcc 的环境验证。
