# code-viewer: unified build for the web UI (Vue/Vite) and the server (Go).
#
# Configure once, then build and run targets:
#   cmake -S . -B build -DREPO=/path/to/repo -DADDR=127.0.0.1:8765
#   cmake --build build                       # frontend + bin/code-viewer
#   cmake --build build --target run          # serve REPO on ADDR
#   cmake --build build --target help         # list every target
#
# web/vite.config.ts proxies /api to 127.0.0.1:8765. If you change ADDR, change it there too.

cmake_minimum_required(VERSION 3.20)
project(code-viewer NONE)

# ---- user options ---------------------------------------------------------
set(REPO "${CMAKE_SOURCE_DIR}" CACHE PATH "Git repository to browse")
set(ADDR "127.0.0.1:8765" CACHE STRING "Server listen address (keep it on localhost)")

# ---- tools ----------------------------------------------------------------
find_program(NPM_EXE npm REQUIRED)
find_program(GO_EXE go REQUIRED)
find_program(GOFMT_EXE gofmt REQUIRED)
find_program(CURL_EXE curl REQUIRED)

# ---- paths ----------------------------------------------------------------
set(WEB_DIR    "${CMAKE_SOURCE_DIR}/web")
set(SERVER_DIR "${CMAKE_SOURCE_DIR}/server")
set(BIN_DIR    "${CMAKE_SOURCE_DIR}/bin")
set(BIN        "${BIN_DIR}/code-viewer")
set(BIN_DEBUG  "${BIN_DIR}/code-viewer-debug")
set(DEPS_STAMP "${WEB_DIR}/node_modules/.install-stamp")
set(WEB_STAMP  "${WEB_DIR}/.build-stamp")

file(GLOB_RECURSE WEB_SOURCES CONFIGURE_DEPENDS "${WEB_DIR}/src/*")
set(WEB_INPUTS
  "${WEB_DIR}/index.html"
  "${WEB_DIR}/vite.config.ts"
  "${WEB_DIR}/tsconfig.json"
  "${WEB_DIR}/package.json"
  ${WEB_SOURCES})
file(GLOB_RECURSE GO_SOURCES CONFIGURE_DEPENDS "${SERVER_DIR}/*.go")
set(GO_INPUTS ${GO_SOURCES} "${SERVER_DIR}/go.mod")

# ---- frontend -------------------------------------------------------------
add_custom_command(
  OUTPUT ${DEPS_STAMP}
  COMMAND ${NPM_EXE} install
  COMMAND ${CMAKE_COMMAND} -E touch ${DEPS_STAMP}
  WORKING_DIRECTORY ${WEB_DIR}
  DEPENDS "${WEB_DIR}/package.json"
  COMMENT "Installing frontend dependencies")
add_custom_target(web-deps DEPENDS ${DEPS_STAMP})

# Builds into server/webdist (see vite.config.ts), which go:embed picks up.
add_custom_command(
  OUTPUT ${WEB_STAMP}
  COMMAND ${NPM_EXE} run build
  COMMAND ${CMAKE_COMMAND} -E touch ${WEB_STAMP}
  WORKING_DIRECTORY ${WEB_DIR}
  DEPENDS ${DEPS_STAMP} ${WEB_INPUTS}
  COMMENT "Building frontend")
add_custom_target(web DEPENDS ${WEB_STAMP})

# ---- backend --------------------------------------------------------------
add_custom_command(
  OUTPUT ${BIN}
  COMMAND ${CMAKE_COMMAND} -E make_directory ${BIN_DIR}
  COMMAND ${GO_EXE} build -o ${BIN} .
  WORKING_DIRECTORY ${SERVER_DIR}
  DEPENDS ${WEB_STAMP} ${GO_INPUTS}
  COMMENT "Building server")
add_custom_target(backend DEPENDS ${BIN})

# Race-detector build for chasing concurrency bugs.
add_custom_command(
  OUTPUT ${BIN_DEBUG}
  COMMAND ${CMAKE_COMMAND} -E make_directory ${BIN_DIR}
  COMMAND ${GO_EXE} build -race -o ${BIN_DEBUG} .
  WORKING_DIRECTORY ${SERVER_DIR}
  DEPENDS ${WEB_STAMP} ${GO_INPUTS}
  COMMENT "Building server with race detector")
add_custom_target(backend-race DEPENDS ${BIN_DEBUG})

# ---- default: build everything --------------------------------------------
add_custom_target(build ALL DEPENDS backend)

# ---- run / debug ----------------------------------------------------------
add_custom_target(run
  COMMAND ${BIN} -repo "${REPO}" -addr ${ADDR}
  DEPENDS backend
  WORKING_DIRECTORY ${CMAKE_SOURCE_DIR}
  USES_TERMINAL
  COMMENT "Serving ${REPO} on http://${ADDR}")

add_custom_target(debug
  COMMAND ${BIN_DEBUG} -debug -repo "${REPO}" -addr ${ADDR}
  DEPENDS backend-race
  WORKING_DIRECTORY ${CMAKE_SOURCE_DIR}
  USES_TERMINAL
  COMMENT "Serving with race detector and request/git logging")

# Development: run these two in separate terminals.
#   Terminal 1: cmake --build build --target dev-server
#   Terminal 2: cmake --build build --target dev-web   (Vite on http://127.0.0.1:5173)
add_custom_target(dev-server
  COMMAND ${GO_EXE} run . -debug -repo "${REPO}" -addr ${ADDR}
  DEPENDS web
  WORKING_DIRECTORY ${SERVER_DIR}
  USES_TERMINAL
  COMMENT "Go server with -debug logging")

add_custom_target(dev-web
  COMMAND ${NPM_EXE} run dev
  DEPENDS web-deps
  WORKING_DIRECTORY ${WEB_DIR}
  USES_TERMINAL
  COMMENT "Vite dev server with hot reload")

# ---- checks ---------------------------------------------------------------
add_custom_target(check-web
  COMMAND ${NPM_EXE} exec -- vue-tsc --noEmit
  DEPENDS web-deps
  WORKING_DIRECTORY ${WEB_DIR}
  COMMENT "Type-checking frontend")

add_custom_target(check-go
  COMMAND ${GO_EXE} vet ./...
  COMMAND ${GO_EXE} test ./...
  COMMAND ${CMAKE_COMMAND} -DGOFMT_EXE=${GOFMT_EXE} -DSERVER_DIR=${SERVER_DIR} -P ${CMAKE_SOURCE_DIR}/cmake/check-gofmt.cmake
  DEPENDS web
  WORKING_DIRECTORY ${SERVER_DIR}
  COMMENT "Vetting and gofmt-checking server")

add_custom_target(check DEPENDS check-web check-go)

# ---- smoke test -----------------------------------------------------------
# Needs a running server (run or dev-server) on ADDR.
add_custom_target(smoke
  COMMAND sh -c "${CURL_EXE} -fsS 'http://${ADDR}/api/status' && echo && ${CURL_EXE} -fsS 'http://${ADDR}/api/log?n=3' && echo && ${CURL_EXE} -fsS 'http://${ADDR}/api/tree' && echo"
  COMMENT "Querying the running server")

# ---- cleanup --------------------------------------------------------------
add_custom_target(clean-artifacts
  COMMAND ${CMAKE_COMMAND} -E rm -rf ${BIN_DIR} "${SERVER_DIR}/webdist/assets" ${WEB_STAMP} ${DEPS_STAMP}
  COMMENT "Removing build artifacts")

# ---- docker -----------------------------------------------------------------
# The image builds the UI, embeds it in the Go binary and runs it with git.
#   cmake --build build --target docker-build
#   cmake --build build --target docker-run -DREPO=/path/to/repo
# docker-run mounts REPO at /repo, your ~/.Trash (so deletes are recoverable in
# Finder) and ~/.gitconfig (so commits use your name and email), and runs as your
# UID/GID so new files are not owned by root.
set(IMAGE "code-viewer:latest" CACHE STRING "Docker image name and tag")
set(PORT "8765" CACHE STRING "Host port for docker-run (bound to 127.0.0.1 only)")
find_program(DOCKER_EXE docker)

add_custom_target(docker-build
  COMMAND ${DOCKER_EXE} build -t ${IMAGE} "${CMAKE_SOURCE_DIR}"
  WORKING_DIRECTORY ${CMAKE_SOURCE_DIR}
  COMMENT "Building Docker image ${IMAGE}")

add_custom_target(docker-run
  COMMAND sh -c "mkdir -p \"$ENV{HOME}/.Trash\"; GC=''; [ -f \"$ENV{HOME}/.gitconfig\" ] && GC=\"-v $ENV{HOME}/.gitconfig:/etc/gitconfig:ro\"; ${DOCKER_EXE} run --rm -it --name code-viewer -p 127.0.0.1:${PORT}:8765 -u $(id -u):$(id -g) -v \"${REPO}:/repo\" -v \"$ENV{HOME}/.Trash:/trash\" $GC ${IMAGE}"
  WORKING_DIRECTORY ${CMAKE_SOURCE_DIR}
  USES_TERMINAL
  COMMENT "Running ${IMAGE} on http://127.0.0.1:${PORT} for ${REPO}")
