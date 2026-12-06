# 先启动 mock server

python3 mock_bmc.py 8080

# 编译

cd bmc-upgrade-cpp
mkdir -p build && cd build
cmake .. -DCMAKE_BUILD_TYPE=Release
make bench_upgrade

# 运行压测

./bench_upgrade
