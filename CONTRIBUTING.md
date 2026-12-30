# 参与开发

欢迎提交 [issue](https://github.com/imbytecat/mio/issues) 和 PR。较大的改动请先通过 issue 讨论。

## 开发环境

安装 [mise](https://mise.jdx.dev/) 后，在仓库根目录执行：

```sh
mise install
mise run deps
mise run dev            # 构建面板并启动 Mio
mise run dev:panel      # 在另一个终端运行，通过其输出的地址访问，面板的修改实时生效
mise run generate       # 修改 .proto 后重新生成代码
mise run validate       # 检查、测试并构建 dist/mio
mise run test:mihomo    # 使用官方 Mihomo 校验 Mio 生成的配置和支持的设置
mise run test:race      # 启用竞态检测运行 Go 测试
mise run audit          # 检查代码和依赖的已知漏洞
mise run image          # 构建本机架构的镜像
mise run test:image     # 构建镜像，并测试各种启动方式
mise run release X.Y.Z  # 发布 main 上已推送的提交
```

## 提交

提交前运行 `mise run validate`。另外：

- 修改读取、检查或生成配置的代码后，运行 `mise run test:mihomo`。
- 修改 `Dockerfile` 或启动过程后，运行 `mise run test:image`。
- 修改 Agent 的工具后，运行 `go test ./internal/agent -update`，并检查 `internal/agent/testdata/tools.txt` 的变化。

提交信息遵循 [Conventional Commits](https://www.conventionalcommits.org/zh-hans/)，与代码注释均使用英文。`feat` 和 `fix` 的标题会进入更新说明，须说明用户可感知的变化。

推送到 `main` 后，CI 运行相同的检查并更新 Nightly 版本。`nightly` 标签会移动，拉取标签时使用 `git fetch --tags --force`。

## 结构

后端使用 Go 和 SQLite，面板使用 React。每个包的职责见包注释。

设备的配置文件经过以下三步生成，均不访问网络和数据库：

1. **读取**：`internal/node` 和 `internal/rule` 将各种格式的节点和规则解析为 Mihomo 的格式。支持新的格式时，仅需修改这两个包。
2. **检查**：`internal/profile` 检查设置和引用，计算每个策略组的成员。
3. **生成**：`internal/profile` 输出完整的 Mihomo 配置，将引用展开为节点和规则。

节点、规则集和 GEO 数据库由 `internal/upstream` 获取并保存在数据库中，更新失败时继续使用已有的内容。脚本由 `internal/script` 运行，JavaScript 引擎仅在该包中使用，更换时已有的脚本须继续可用。

Mio 不依赖 [Mihomo](https://github.com/MetaCubeX/mihomo) 的代码，因为 Mihomo 读取配置时不会指出无效的设置，并且会下载文件、修改全局状态。Mio 支持的内容定义在以下位置，`mise run test:mihomo` 将其与 Mihomo 的源码逐项比较，升级 `mise.toml` 中的 Mihomo 后会列出差异：

- 设置：`internal/profile/settings.go`。检查、查找引用和生成均以此为准。
- 节点的字段：`internal/node/check.go`
- 规则类型：`internal/rule/clash.go`
- 面板中显示的默认值：`web/src/lib/defaults.json`

修改配置时仅改写涉及的部分，其余内容保持原样。服务端的实现位于 `internal/yaml`，面板的实现位于 `web/src/lib/yaml`，二者共用 `internal/yaml/page/testdata/edits.txt` 中的用例。

## 兼容

版本号遵循[语义化版本](https://semver.org/lang/zh-CN/)。从 7.1.0 起的任何版本均可直接更新到最新版，无需用户操作。以下内容始终保持兼容：

- 环境变量、命令及其选项
- 镜像的名称和标签，以及镜像中的 `/mio`、`/data` 和 8787 端口
- 数据、备份和配置格式
- 脚本的接口，即 `main` 函数的参数和返回值，以及 `fetch` 等可用的函数
- 设备的配置链接、分享的订阅链接，以及 Agent 的地址 `/mcp` 和密钥
- 已安装的 Mio 更新时依赖的内容：发布文件的名称、`checksums.txt`、`-version` 和 `-check` 选项，以及 `Mio-Panel` 头

其他内容可随时更改，不保留旧格式，包括 `/api` 和 MCP 的工具：面板与程序一同发布，Agent 每次连接时重新读取工具。

### 数据库迁移

数据库格式带有编号，更新后首次启动或恢复旧备份时自动转换。数据表、节点来源和规则集的字段或已保存内容的格式发生变化时：

1. 在 `internal/store/convert.go` 中增加一步，实现从上一个格式的转换。
2. 将新增的内容添加到 `internal/server/compat_test.go` 的 `makeSample`，然后运行 `go test ./internal/server -run TestFormats -update`，生成新格式的样本。
3. 运行 `go test ./internal/store`，按提示更新 `TestFormatCoversData`。

样本为每个格式的真实数据，保存在 `internal/store/testdata` 中。测试使用样本启动 Mio，确认登录、设备的配置文件和 Agent 的密钥保持不变，且内容可正常修改和发布。每次推送都会发布 Nightly，因此已推送的迁移和样本不再修改。

## 接口

面板通过 [ConnectRPC](https://connectrpc.com/) 调用服务端，接口定义在 [proto/mio/v1](proto/mio/v1)，路径以 `/api` 开头。生成的代码需一同提交。

- 除查询登录状态、初始化、登录和退出外，所有方法都要求登录。登录状态保存在 Cookie 中。
- `SaveDraft` 和 `Publish` 须提供所依据的修订号，草稿已被修改时返回 `ABORTED` 和 `DraftConflict`。
- 配置存在错误时，`Publish`、`CreateDevice` 和 `UpdateDevice` 返回 `FAILED_PRECONDITION` 和 `PublishDiagnostics`。
- 设备的配置和分享的节点（`/sub/{token}`）、GEO 数据库（`/sub/{token}/geo/{name}`）和备份（`/api/backup`）通过普通 HTTP 传输。分享的节点根据 `User-Agent` 返回 Mihomo 配置或节点链接，也可通过 `format=mihomo` 或 `format=links` 指定。无法用链接完整表示的节点仅包含在 Mihomo 配置中。
- 每个响应的 `Mio-Panel` 头标识服务端内置的面板版本。Mio 更新后，已打开的旧面板据此提示重新加载。
- MCP 位于 `/mcp`，其工具在进程内调用同一套接口。MCP 须支持面板的全部功能，因此功能均在服务端实现，而非仅在面板中实现。新增方法或字段后，`internal/agent` 的测试会列出尚未被任何工具使用的部分，无需开放的须在测试中说明原因。
