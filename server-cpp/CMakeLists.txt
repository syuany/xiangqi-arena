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
include(FetchContent)

find_package(Threads REQUIRED)

# ---------------------------------------------------------------------------
# 0. Third-Party Open-Source Dependencies (find_package first, FetchContent fallback)
# ---------------------------------------------------------------------------
find_package(nlohmann_json 3.11.0 QUIET)
if(NOT nlohmann_json_FOUND)
  set(JSON_BuildTests OFF CACHE BOOL "" FORCE)
  set(JSON_Install OFF CACHE BOOL "" FORCE)
  FetchContent_Declare(
    nlohmann_json
    URL https://github.com/nlohmann/json/releases/download/v3.11.3/json.tar.xz
    DOWNLOAD_EXTRACT_TIMESTAMP TRUE
  )
  FetchContent_MakeAvailable(nlohmann_json)
endif()

find_package(spdlog 1.12.0 QUIET)
if(NOT spdlog_FOUND)
  set(SPDLOG_BUILD_EXAMPLE OFF CACHE BOOL "" FORCE)
  set(SPDLOG_BUILD_TESTS OFF CACHE BOOL "" FORCE)
  set(SPDLOG_BUILD_BENCH OFF CACHE BOOL "" FORCE)
  set(SPDLOG_INSTALL OFF CACHE BOOL "" FORCE)
  FetchContent_Declare(
    spdlog
    GIT_REPOSITORY https://github.com/gabime/spdlog.git
    GIT_TAG v1.15.0
    GIT_SHALLOW TRUE
  )
  FetchContent_MakeAvailable(spdlog)
endif()

if(BUILD_TESTING)
  find_package(GTest QUIET)
  if(NOT GTest_FOUND)
    set(gtest_force_shared_crt ON CACHE BOOL "" FORCE)
    set(INSTALL_GTEST OFF CACHE BOOL "" FORCE)
    set(BUILD_GMOCK OFF CACHE BOOL "" FORCE)
    FetchContent_Declare(
      googletest
      GIT_REPOSITORY https://github.com/google/googletest.git
      GIT_TAG v1.15.2
      GIT_SHALLOW TRUE
    )
    FetchContent_MakeAvailable(googletest)
  endif()
endif()

# ---------------------------------------------------------------------------
# 1. Pure C++20 Game Rules Engine (零网络依赖，便于单元测试与 perf 基准测试)
# ---------------------------------------------------------------------------
add_library(xiangqi_engine STATIC
  engine/src/jieqi_logic.cc
)
target_include_directories(xiangqi_engine PUBLIC
  common/include
  engine/include
)
target_link_libraries(xiangqi_engine PUBLIC Threads::Threads)
xiangqi_apply_warnings(xiangqi_engine)

# ---------------------------------------------------------------------------
# 2. Pure C++20 Imperfect-Information Jieqi AI Search Engine (跨平台静态库)
# ---------------------------------------------------------------------------
add_library(xiangqi_ai STATIC
  ai/src/zobrist.cc
  ai/src/search_engine.cc
)
target_include_directories(xiangqi_ai PUBLIC
  common/include
  ai/include
)
target_link_libraries(xiangqi_ai PUBLIC
  xiangqi_engine
  Threads::Threads
)
xiangqi_apply_warnings(xiangqi_ai)

# ---------------------------------------------------------------------------
# 3. Cross-Platform Battle Room State Machine & Std Timer Scheduler
# ---------------------------------------------------------------------------
add_library(xiangqi_battle STATIC
  common/src/std_timer_scheduler.cc
  battle/src/room.cc
  battle/src/room_manager.cc
)
target_include_directories(xiangqi_battle PUBLIC
  common/include
  battle/include
)
target_link_libraries(xiangqi_battle PUBLIC
  xiangqi_engine
  Threads::Threads
)
xiangqi_apply_warnings(xiangqi_battle)

# 跨平台 JSON-Line 桥接进程：供 Go Gateway 在 Windows 本地直接驱动权威 C++ 引擎
add_executable(battle_bridge
  battle/src/bridge_main.cc
)
target_link_libraries(battle_bridge PRIVATE
  xiangqi_ai
  xiangqi_battle
  xiangqi_engine
  nlohmann_json::nlohmann_json
)
xiangqi_apply_warnings(battle_bridge)

# ---------------------------------------------------------------------------
# 4. Optional Protobuf + gRPC Generated Library (由 `make proto` 生成到 gen/)
# ---------------------------------------------------------------------------
set(XIANGQI_PROTO_TARGETS "")
set(XIANGQI_HAS_GRPC_DEF OFF)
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
    set(XIANGQI_HAS_GRPC_DEF ON)
  else()
    message(STATUS "gRPC proto stubs not found in server-cpp/gen/. Run `make proto` on Linux to enable full gRPC wiring.")
  endif()
endif()

# ---------------------------------------------------------------------------
# 5. Linux Battle Room Server (epoll + timerfd 时间轮 + 房间状态机 + gRPC)
# ---------------------------------------------------------------------------
if(CMAKE_SYSTEM_NAME STREQUAL "Linux")
  add_library(xiangqi_linux_runtime STATIC
    common/src/timing_wheel.cc
  )
  target_include_directories(xiangqi_linux_runtime PUBLIC common/include)
  target_link_libraries(xiangqi_linux_runtime PUBLIC Threads::Threads)
  xiangqi_apply_warnings(xiangqi_linux_runtime)

  add_executable(battle_server
    battle/src/battle_service.cc
    battle/src/main.cc
  )
  target_include_directories(battle_server PRIVATE battle/include)
  target_link_libraries(battle_server PRIVATE
    xiangqi_battle
    xiangqi_engine
    xiangqi_linux_runtime
    spdlog::spdlog_header_only
    ${XIANGQI_PROTO_TARGETS}
  )
  if(XIANGQI_HAS_GRPC_DEF)
    target_compile_definitions(battle_server PRIVATE XIANGQI_HAS_GRPC=1)
  endif()
  xiangqi_apply_warnings(battle_server)

  add_executable(ai_server
    ai/src/ai_service.cc
    ai/src/main.cc
  )
  target_include_directories(ai_server PRIVATE ai/include)
  target_link_libraries(ai_server PRIVATE
    xiangqi_ai
    xiangqi_engine
    spdlog::spdlog_header_only
    ${XIANGQI_PROTO_TARGETS}
  )
  if(XIANGQI_HAS_GRPC_DEF)
    target_compile_definitions(ai_server PRIVATE XIANGQI_HAS_GRPC=1)
  endif()
  xiangqi_apply_warnings(ai_server)
else()
  message(STATUS "Non-Linux host detected: skipping Linux epoll/timerfd battle_server & ai_server targets. xiangqi_engine, xiangqi_battle, battle_bridge & tests remain enabled.")
endif()

# ---------------------------------------------------------------------------
# 6. Unit Tests (GoogleTest)
# ---------------------------------------------------------------------------
if(BUILD_TESTING)
  add_executable(jieqi_logic_test tests/jieqi_logic_test.cc)
  target_link_libraries(jieqi_logic_test PRIVATE
    xiangqi_engine
    GTest::gtest_main
  )
  xiangqi_apply_warnings(jieqi_logic_test)
  add_test(NAME jieqi_logic_test COMMAND jieqi_logic_test)

  add_executable(room_manager_test tests/room_manager_test.cc)
  target_link_libraries(room_manager_test PRIVATE
    xiangqi_battle
    xiangqi_engine
    GTest::gtest_main
  )
  xiangqi_apply_warnings(room_manager_test)
  add_test(NAME room_manager_test COMMAND room_manager_test)

  add_executable(ai_engine_test tests/ai_engine_test.cc)
  target_link_libraries(ai_engine_test PRIVATE
    xiangqi_ai
    xiangqi_battle
    xiangqi_engine
    GTest::gtest_main
  )
  xiangqi_apply_warnings(ai_engine_test)
  add_test(NAME ai_engine_test COMMAND ai_engine_test)

  if(CMAKE_SYSTEM_NAME STREQUAL "Linux")
    add_executable(timing_wheel_test tests/timing_wheel_test.cc)
    target_link_libraries(timing_wheel_test PRIVATE
      xiangqi_linux_runtime
      xiangqi_battle
      xiangqi_engine
      GTest::gtest_main
    )
    xiangqi_apply_warnings(timing_wheel_test)
    add_test(NAME timing_wheel_test COMMAND timing_wheel_test)
  endif()
endif()
