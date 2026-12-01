# AGENTS.md

本文件给在本仓库工作的 AI 代理和开发者阅读。只记录长期稳定的约定，不记录目录结构或具体实现细节。

## 项目

code-viewer 是一个轻量的本地网页工具，用于浏览、编辑源码和管理 git 仓库，定位类似 code-server 但更轻量。目标用户是单人本地使用。

## 技术栈

- 后端：Go，只使用标准库，通过本机 `git` 命令完成操作。
- 前端：Vue 3 + TypeScript + Vite，编辑器使用 CodeMirror 6。
- 前端构建产物通过 `go:embed` 打入 Go 二进制，最终只分发一个可执行文件。

## 构建与运行

统一使用 CMake 作为入口，常用目标：

- `cmake -S . -B build` 配置，`cmake --build build` 构建前端和后端。
- `--target run`：运行服务；`--target debug`：带日志和竞态检测运行。
- `--target dev-server` 与 `--target dev-web`：分别启动后端和前端热更新，用于开发。
- `--target check`：类型检查、`go vet` 和 `gofmt` 检查，提交前应当通过。
- `--target docker-build` 与 `--target docker-run`：Docker 构建与运行。

Docker Compose 的示例见仓库根目录的 `docker-compose.yml`，配置通过 `.env` 提供，`.env` 不进入版本库。

## 安全约定

- 默认只监听 `127.0.0.1`。监听其他地址（局域网地址或 `0.0.0.0`）必须同时指定访问令牌（`-token` 或环境变量 `CV_TOKEN`），否则服务拒绝启动；令牌生效时，所有 `/api` 请求都必须携带它。接口可以写文件并提交，对外暴露等同于授权任意访问，因此不要在没有令牌的情况下开放。
- 所有路径必须经过统一的解析函数，防止越出仓库目录，并禁止访问 `.git` 目录。
- 删除操作默认移入废纸篓，不做永久删除，除非用户明确要求。
- 不提供强制推送、丢弃全部修改等高风险操作，除非用户明确要求。

## 代码约定

- 后端默认只依赖标准库。第三方依赖只能在 `docs/design/` 中的设计文档经过审阅后引入，并在设计中写明理由。目前已批准的后端依赖：WebSocket 库 `github.com/coder/websocket`（代码跳转功能，见 `docs/design/code-navigation.md`）。
- 新增前端依赖也需要在设计文档中写明理由。
- 提交前运行 `check`，确保类型检查、vet 和 gofmt 均通过。
- 界面文字使用中文；代码标识符、注释和提交信息使用英文。
- 图标按钮只显示图形，文字放在 `title` 和 `aria-label` 中。

## 发布流程

- 版本号使用语义化版本，标签格式为 `v<主>.<次>.<修订>`，例如 `v0.1.0`。
- 发布前必须在 `docs/releases/<标签>.md` 写好本版本所有改动的总结。该文件会作为 GitHub Release 的描述。缺少该文件时，发布工作流会失败。
- 推送标签即触发发布工作流，构建 macOS 和 Linux 的 amd64、arm64 四个二进制，附带 `SHA256SUMS`。
- 手动运行发布工作流不会创建 Release，只生成构建产物，用于验证。

## 提交约定

- 每次提交只包含一个逻辑改动。
- 提交信息用英文简述改动内容，首行不超过 72 个字符。
- 不提交 `.env`、`bin/`、`build/`、`web/node_modules/` 和前端构建产物。
