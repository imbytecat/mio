# 参与开发

欢迎提 [issue](https://github.com/imbytecat/mio/issues) 和 PR。较大的改动请先提 issue 商量，再开始写代码。

## 开始

安装 [mise](https://mise.jdx.dev/) 后，在仓库根目录执行：

```sh
mise install
mise run deps
mise run dev            # 构建面板并启动 Mio
mise run dev:panel      # 在另一个终端运行，打开它显示的网址，修改面板后立即可见
mise run generate       # 修改 .proto 后重新生成代码
mise run validate       # 检查、测试并构建 dist/mio
mise run test:mihomo    # 用官方的 Mihomo 核对 Mio 生成的配置和认识的设置
mise run test:race      # 开启竞态检测运行 Go 测试
mise run audit          # 检查代码和依赖的已知漏洞
mise run image          # 构建本机架构的镜像
mise run test:image     # 构建镜像，并试着用各种方式启动它
mise run release X.Y.Z  # 发布 main 上已推送的提交
```

## 提交

提交前运行 `mise run validate`。另外：

- 改动了读取、检查或生成配置的代码时，运行 `mise run test:mihomo`。
- 改动了 `Dockerfile` 或启动过程时，运行 `mise run test:image`。
- 改动了 Agent 的工具时，运行 `go test ./internal/agent -update`，再检查 `internal/agent/testdata/tools.txt` 的变化。

提交信息使用 [Conventional Commits](https://www.conventionalcommits.org/zh-hans/)，和代码注释一样用英文写。`feat` 和 `fix` 的标题会进入更新说明，要写明用户能感受到的变化。

推送到 `main` 后，CI 运行同样的检查，然后更新 Nightly 版。`nightly` 标签会移动，拉取标签时使用 `git fetch --tags --force`。

## 结构

后端使用 Go 和 SQLite，面板使用 React。每个包的开头说明了它的职责。

配置经过三步变成设备的文件，这三步不接触网络和数据库：

1. **读取**：`internal/node` 和 `internal/rule` 把各种格式的节点和规则读成 Mihomo 的形式。支持新的格式只需要改这里。
2. **检查**：`internal/profile` 检查设置和引用，算出每个策略组的成员。
3. **生成**：同一个包写出完整的 Mihomo 配置，把引用换成节点和规则本身。

Mio 不依赖 [Mihomo](https://github.com/MetaCubeX/mihomo) 的代码：它读取配置时不指出写错的设置，还会下载文件、改变全局状态。Mio 认识的内容写在下面几处，`mise run test:mihomo` 将它们与 Mihomo 的源码逐项比较，升级 `mise.toml` 中的 Mihomo 后会列出差异：

- 设置：`internal/profile/settings.go`。检查、查找引用和生成都以它为准。
- 节点的字段：`internal/node/check.go`
- 规则类型：`internal/rule/clash.go`
- 面板显示的默认值：`web/src/lib/defaults.json`

修改配置时只改写涉及的部分，其余内容一字不变。服务端的实现在 `internal/yaml`，面板的实现在 `web/src/lib/yaml`，两边共用 `internal/yaml/page/testdata/edits.txt` 中的用例。

## 兼容

版本号遵循[语义化版本](https://semver.org/lang/zh-CN/)。从 7.1.0 起的任何版本都能直接更新到最新版，用户不需要做任何事。下面几样一直可以使用：

- 环境变量、命令和它们的选项
- 镜像的名称和标签，以及其中的 `/mio`、`/data` 和 8787 端口
- 数据、备份和配置的写法
- 设备的配置链接，Agent 的地址 `/mcp` 和密钥
- 已安装的 Mio 更新时依赖的内容：发布文件的名称、`checksums.txt`、`-version` 和 `-check` 选项，以及 `Mio-Panel` 头

其他内容随时可以改变，不保留旧写法。面板和程序一起发布，Agent 每次连接时重新读取工具，所以 `/api` 和 MCP 的工具也是如此。

### 数据库迁移

数据库的格式有编号，更新后 Mio 第一次启动时自动转换，恢复旧备份时也一样。表、节点来源和规则集的字段，或保存的内容的写法有变化时：

1. 在 `internal/store/convert.go` 中增加一步，写明怎样把上一个格式的数据转换过来。
2. 把新增的内容写进 `internal/server/compat_test.go` 的 `makeSample`，再运行 `go test ./internal/server -run TestFormats -update`，生成新格式的样本。
3. 运行 `go test ./internal/store`，按提示更新 `TestFormatCoversData`。

样本是每个格式的真实数据，在 `internal/store/testdata` 中。测试用它们启动 Mio，检查登录、设备的文件和 Agent 的密钥都和原来一样，内容也能照常修改和发布。已推送的迁移和样本不再修改，因为每次推送都会发布 Nightly。

## 接口

面板通过 [ConnectRPC](https://connectrpc.com/) 调用服务端，接口定义在 [proto/mio/v1](proto/mio/v1)，路径以 `/api` 开头。生成的代码需要一同提交。

- 除查询登录状态、初始化、登录和退出外，所有方法都要求登录。登录状态保存在 Cookie 中。
- `SaveDraft` 和 `Publish` 要求给出所依据的修订号，草稿已被修改时返回 `ABORTED` 和 `DraftConflict`。
- 配置有错误时，`Publish`、`CreateDevice` 和 `UpdateDevice` 返回 `FAILED_PRECONDITION` 和 `PublishDiagnostics`。
- 设备的配置（`/sub/{token}`）、GEO 数据库（`/sub/{token}/geo/{name}`）和备份（`/api/backup`）通过普通的 HTTP 传输。
- 每个响应的 `Mio-Panel` 头标明服务端带的是哪一份面板。Mio 更新后，还开着的旧面板由此发现变化，提示重新加载。
- MCP 位于 `/mcp`，它的工具在进程内调用同一套接口。面板能做的，MCP 也要能做，所以功能都做在服务端，不只写在面板里。增加了方法或字段后，`internal/agent` 的测试会指出还没有哪个工具使用它。不需要开放的，在测试中写明原因。
