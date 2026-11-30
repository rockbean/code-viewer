# code-viewer

一个轻量的本地网页工具，用来浏览、编辑源码，并查看 git 差异。

- 文件：目录树、打开和编辑文件、`⌘S` / `Ctrl+S` 保存
- Git：工作区 vs HEAD 的 diff；任意两个提交之间的 diff；暂存、取消暂存、提交；提交历史

后端是 Go 标准库，调用本机 `git`。前端是 Vue 3 + TypeScript + Vite。构建后的前端会通过 `go:embed` 打进二进制。

## 构建与运行

```bash
# 1. 构建前端（输出到 server/webdist）
cd web
npm install
npm run build

# 2. 构建并运行后端，指定要管理的仓库
cd ../server
go build -o ../code-viewer .
../code-viewer -repo /path/to/your/repo
# 浏览器打开 http://127.0.0.1:8765
```

开发时可以另开终端运行 `cd web && npm run dev`，它会把 `/api` 代理到 Go 服务（默认 8765 端口）。

## Docker

```bash
cmake --build build --target docker-build
cmake --build build --target docker-run -DREPO=/path/to/repo
# 浏览器打开 http://127.0.0.1:8765
```

- 容器只能访问挂载进来的仓库（`/repo`）。界面里“打开目录”需要填写容器内的路径。
- 删除会移到挂载的 `~/.Trash`，可以在访达中恢复。
- 以你的 UID/GID 运行，并挂载 `~/.gitconfig`，因此提交使用你的用户名和邮箱。
- 只需要使用 `docker` 命令时，可以直接运行：
  `docker build -t code-viewer .`，然后
  `docker run --rm -p 127.0.0.1:8765:8765 -v /path/to/repo:/repo -v ~/.Trash:/trash -e CV_TRASH_DIR=/trash code-viewer`

## 注意

- 服务只监听 `127.0.0.1`，不要改成对外地址，因为接口可以写文件并提交。
- 只允许修改已存在的普通文件，不能新建或删除文件。
- 拒绝访问 `.git` 目录，并限制 2 MB 以内的文本文件。
- 工作区 diff 只包含被 git 跟踪的文件，未跟踪的新文件需先暂存才会显示。
