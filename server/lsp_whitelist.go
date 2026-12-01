// Language server whitelist. Only the entries below can ever be started: a request
// picks a language key, never a program name or an argument.
package main

// lspSpec is one language server: the executable looked up on PATH, its fixed
// arguments, and a hint shown when the executable is missing.
type lspSpec struct {
	name string
	args []string
	hint string
}

// lspWhitelist maps a language key to the server that handles it. It is filled
// in init so that every entry stays on its own line.
var lspWhitelist = map[string]lspSpec{}

func init() {
	lspWhitelist["go"] = lspSpec{name: "gopls", hint: "安装：go install golang.org/x/tools/gopls@latest"}
	lspWhitelist["c"] = lspSpec{name: "clangd", hint: "安装 clangd（例如 brew install llvm），并在仓库根生成 compile_commands.json"}
	lspWhitelist["cpp"] = lspWhitelist["c"]
	lspWhitelist["objc"] = lspWhitelist["c"]
	lspWhitelist["objcpp"] = lspWhitelist["c"]
	lspWhitelist["swift"] = lspSpec{name: "sourcekit-lsp", hint: "需要安装 Xcode，sourcekit-lsp 随 Xcode 工具链提供"}
	lspWhitelist["rust"] = lspSpec{name: "rust-analyzer", hint: "安装：rustup component add rust-analyzer"}
	lspWhitelist["java"] = lspSpec{name: "jdtls", hint: "需要安装 Eclipse JDT.LS（jdtls），并确保其可执行文件在 PATH 中"}
	lspWhitelist["typescript"] = lspSpec{name: "typescript-language-server", args: []string{"--stdio"}, hint: "安装：npm install -g typescript typescript-language-server"}
	lspWhitelist["javascript"] = lspWhitelist["typescript"]
}

// lspError is an error the browser can show: a short code, a message, and an
// optional fix hint.
type lspError struct {
	code    string
	message string
	hint    string
}

func (e *lspError) Error() string {
	return e.message
}
