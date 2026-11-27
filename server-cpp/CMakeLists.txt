cmake_minimum_required(VERSION 3.20)
project(xiangqi_arena_cpp VERSION 0.1.0 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)
set(CMAKE_EXPORT_COMPILE_COMMANDS ON)

option(ENABLE_GRPC "Enable gRPC + Protobuf service wiring (requires libgrpc++/protobuf on Linux)" ON)
option(ENABLE_SANITIZERS "Enable ASan + UBSan in Debug builds on Linux" ON)

include(cmake/CompilerWarnings.cmake)
include(CTest)

find_package(Threads REQUIRED)

# ---------------------------------------------------------------------------
# 1. Pure C++20 Game Rules Engine (零网络依赖，便于单元测试与 perf 基准测试)
# ---------------------------------------------------------------------------
add_library(xiangqi_engine STATIC
  engine/src/jieqi_logic.cpp
)
target_include_directories(xiangqi_engine PUBLIC
  common/include
  engine/include
)
target_link_libraries(xiangqi_engine PUBLIC Threads::Threads)
xiangqi_apply_warnings(xiangqi_engine)

# ---------------------------------------------------------------------------
# 2. Optional Protobuf + gRPC Generated Library (由 `make proto` 生成到 gen/)
# ---------------------------------------------------------------------------
set(XIANGQI_PROTO_TARGETS "")
if(ENABLE_GRPC)
  find_package(Protobuf CONFIG QUIET)
  if(NOT Protobuf_FOUND)
    find_package(Protobuf REQUIRED)
  endif()
  find_package(gRPC CONFIG QUIET)

  file(GLOB_RECURSE GEN_PROTO_SRCS "${CMAKE_CURRENT_SOURCE_DIR}/gen/*.cc")
  if(GEN_PROTO_SRCS AND gRPC_FOUND)
    add_library(xiangqi_proto STATIC ${GEN_PROTO_SRCS})
    target_include_directories(xiangqi_proto PUBLIC "${CMAKE_CURRENT_SOURCE_DIR}/gen")
    target_link_libraries(xiangqi_proto PUBLIC gRPC::grpc++ protobuf::libprotobuf)
    set(XIANGQI_PROTO_TARGETS xiangqi_proto)
  else()
    message(STATUS "gRPC proto stubs not found in server-cpp/gen/. Run `make proto` on Linux to enable full gRPC wiring.")
  endif()
endif()

# ---------------------------------------------------------------------------
# 3. Linux Battle Room Server (epoll + timerfd 时间轮 + 房间状态机 + gRPC)
# ---------------------------------------------------------------------------
if(CMAKE_SYSTEM_NAME STREQUAL "Linux")
  add_library(xiangqi_linux_runtime STATIC
    common/src/timing_wheel.cpp
  )
  target_include_directories(xiangqi_linux_runtime PUBLIC common/include)
  target_link_libraries(xiangqi_linux_runtime PUBLIC Threads::Threads)
  xiangqi_apply_warnings(xiangqi_linux_runtime)

  add_executable(battle_server
    battle/src/room_manager.cpp
    battle/src/main.cpp
  )
  target_include_directories(battle_server PRIVATE battle/include)
  target_link_libraries(battle_server PRIVATE
    xiangqi_engine
    xiangqi_linux_runtime
    ${XIANGQI_PROTO_TARGETS}
  )
  xiangqi_apply_warnings(battle_server)

  add_executable(ai_server
    ai/src/main.cpp
  )
  target_include_directories(ai_server PRIVATE ai/include)
  target_link_libraries(ai_server PRIVATE
    xiangqi_engine
    ${XIANGQI_PROTO_TARGETS}
  )
  xiangqi_apply_warnings(ai_server)
else()
  message(STATUS "Non-Linux host detected: skipping Linux epoll/timerfd battle_server & ai_server targets. Pure xiangqi_engine + tests remain enabled.")
endif()

# ---------------------------------------------------------------------------
# 4. Unit Tests
# ---------------------------------------------------------------------------
if(BUILD_TESTING)
  add_executable(jieqi_logic_test tests/jieqi_logic_test.cpp)
  target_link_libraries(jieqi_logic_test PRIVATE xiangqi_engine)
  xiangqi_apply_warnings(jieqi_logic_test)
  add_test(NAME jieqi_logic_test COMMAND jieqi_logic_test)
endif()
