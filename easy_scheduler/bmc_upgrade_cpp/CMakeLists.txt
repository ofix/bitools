cmake_minimum_required(VERSION 3.14)
project(bmc_upgrade_cpp CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

# 查找 CURL（用于 HTTPS）
find_package(CURL REQUIRED)

add_executable(bmc_upgrade
    src/transport.cpp
    src/pool.cpp
    src/device.cpp
    src/manager.cpp
    src/main.cpp
)

target_include_directories(bmc_upgrade PRIVATE include)
target_link_libraries(bmc_upgrade PRIVATE CURL::libcurl pthread)


# 在原有 CMakeLists.txt 末尾添加

add_executable(bench_upgrade
    src/transport.cpp
    src/pool.cpp
    src/device.cpp
    src/manager.cpp
    bench/bench_upgrade.cpp
)

target_include_directories(bench_upgrade PRIVATE include)
target_link_libraries(bench_upgrade PRIVATE CURL::libcurl pthread)

# Release 优化
set_target_properties(bench_upgrade PROPERTIES
    COMPILE_FLAGS "-O2"
)