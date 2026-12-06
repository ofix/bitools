#!/bin/bash

echo "=== BMC 升级框架性能对比测试 ==="
echo ""

# 1. 启动 mock server
echo "[1/4] 启动 Mock BMC Server..."
python3 mock_bmc.py 8080 &
MOCK_PID=$!
sleep 1

# 2. Go 测试
echo "[2/4] 运行 Go 基准测试..."
cd bmc-upgrade-go
go test -bench=BenchmarkUpgrade -benchmem -count=3 2>&1 | tee ../go_bench.log
cd ..

# 3. Rust 测试
echo "[3/4] 运行 Rust 基准测试..."
cd bmc-upgrade-rs
cargo bench --bench bench_upgrade 2>&1 | tee ../rust_bench.log
cd ..

# 4. 清理
echo "[4/4] 清理..."
kill $MOCK_PID 2>/dev/null

echo ""
echo "=== 测试完成 ==="
echo "Go 结果: go_bench.log"
echo "Rust 结果: rust_bench.log"