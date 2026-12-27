# Mio

自托管的 Mihomo 订阅转换与配置管理平台，后端为 Go，面板为 React。

开始前先读：

- [README.md](README.md) 的「开发」：命令、代码结构和管理接口
- [docs/config.md](docs/config.md)：配置格式。它会编译进程序，也是 MCP 提供给 Agent 的说明

## 设计

- 只生成 Mihomo 配置，配置就是 Mihomo 的 YAML。Mihomo 只用于参考和测试，不引入它的代码。
- 不保留向后兼容：不写迁移、旧字段、别名和回退，过时的代码直接删除。存储格式变化时，增加 `internal/store/store.go` 中的 `format`。
- 允许任何重构。从根本上解决问题，不在旧结构上打补丁。
- 面板和 MCP 使用同一套接口，功能对人和 Agent 同样好用。
- 面板要易用、优雅，在手机、触屏、键盘和深色模式下都正常。
- 没有特别说明的，都用工具和框架的默认做法，不另外定制。
- 依赖和工具链保持最新，不添加不必要的依赖和工作流。

## 文字

- 与用户交流用中文。界面、日志、错误信息和文档用中文，代码注释和提交信息用英文。
- 行为变化时，在同一次改动中更新 README.md 和 docs/config.md。

## 提交

- 直接提交并推送到 `main`，不开 PR。
- 不必逐个测试提交，推送前对最终状态运行 `mise run validate`。改动了读取、检查或生成配置的代码时，再运行 `mise run test:mihomo`。
- 改动面板后，在浏览器中实际操作一遍。
- 觉得完成时再核查一遍，直到找不到问题。
- 提交信息使用 Conventional Commits。`feat` 和 `fix` 的标题会进入更新说明，要写明用户能感受到的变化。

## 发布

- `mise run release X.Y.Z` 发布 `main` 上已推送的提交，其余由 CI 完成。
- 正式版和 Nightly 的更新说明都用默认生成的内容，不手写：正式版由 GoReleaser 生成，Nightly 由 GitHub 生成。
- 只保留最新的正式版和 Nightly。新版本发布成功后，再删除旧版本的发布、标签和镜像：CI 需要正式版标签来计算 Nightly 的版本号，不能先删。
