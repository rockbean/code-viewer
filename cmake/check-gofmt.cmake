# Fails when any Go file under server/ is not gofmt-formatted.
# Invoked from CMakeLists.txt as:
#   cmake -DGOFMT_EXE=<gofmt> -DSERVER_DIR=<dir> -P cmake/check-gofmt.cmake

if(NOT DEFINED GOFMT_EXE OR NOT DEFINED SERVER_DIR)
  message(FATAL_ERROR "GOFMT_EXE and SERVER_DIR must be set")
endif()

execute_process(
  COMMAND "${GOFMT_EXE}" -l .
  WORKING_DIRECTORY "${SERVER_DIR}"
  OUTPUT_VARIABLE unformatted
  ERROR_VARIABLE gofmt_err
  RESULT_VARIABLE rc)

if(NOT rc EQUAL 0)
  message(FATAL_ERROR "gofmt failed: ${gofmt_err}")
endif()

string(STRIP "${unformatted}" unformatted)
if(NOT unformatted STREQUAL "")
  message(FATAL_ERROR "gofmt needed for:\n${unformatted}\nRun: gofmt -w server")
endif()

message(STATUS "gofmt: all files formatted")
