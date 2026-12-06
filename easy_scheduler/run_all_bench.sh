#!/bin/bash
#
# 统一压测对比脚本
# 依次运行 Go、Rust、Node.js、C++ 四个版本，收集结果并对比
#
# 用法：./run_all_bench.sh
# 前置条件：
#   - mock_bmc.py 已启动在 8080 端口
#   - 各版本已编译完成
#

set -e

# 在脚本顶部添加
RUN_COUNT=3  # 每个版本运行次数

# 配置
MOCK_PORT=8080
RESULTS_DIR="./bench_results"
TIMESTAMP=$(date +%Y%m%d_%H%M%S)
RESULT_FILE="${RESULTS_DIR}/comparison_${TIMESTAMP}.csv"

# 颜色输出
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# 创建结果目录
mkdir -p "$RESULTS_DIR"

# 写入 CSV 表头
echo "version,completed,failed,elapsed_ms,throughput_per_sec" > "$RESULT_FILE"

# 检查 mock server 是否运行
check_mock_server() {
    if ! curl -s "http://127.0.0.1:${MOCK_PORT}/health" > /dev/null 2>&1; then
        echo -e "${RED}Error: Mock BMC server not running on port ${MOCK_PORT}${NC}"
        echo "Please run: python3 mock_bmc.py ${MOCK_PORT}"
        exit 1
    fi
}

# 解析输出并记录结果
record_result() {
    local version=$1
    local output=$2
    
    # 解析输出格式: "Completed: X, Failed: Y, Elapsed: Zms"
    local completed=$(echo "$output" | grep -oP 'Completed: \K[0-9]+')
    local failed=$(echo "$output" | grep -oP 'Failed: \K[0-9]+')
    local elapsed=$(echo "$output" | grep -oP 'Elapsed: \K[0-9]+')
    
    if [ -z "$completed" ] || [ -z "$failed" ] || [ -z "$elapsed" ]; then
        echo -e "${RED}Failed to parse output for $version${NC}"
        return 1
    fi
    
    # 计算吞吐量（每秒完成设备数）
    local throughput=$(awk "BEGIN {printf \"%.2f\", $completed / ($elapsed / 1000)}")
    
    # 写入 CSV
    echo "${version},${completed},${failed},${elapsed},${throughput}" >> "$RESULT_FILE"
    
    echo -e "${GREEN}✓ ${version}: Completed=${completed}, Failed=${failed}, Elapsed=${elapsed}ms, Throughput=${throughput}/s${NC}"
}

# 运行 Go 版本
run_go() {
    echo -e "\n${YELLOW}Running Go benchmark...${NC}"
    cd ./bmc-upgrade-go
    local output=$(go test -bench=BenchmarkUpgrade -benchmem -count=1 -timeout=120s 2>&1 | tail -5)
    cd ..
    record_result "Go" "$output"
}

# 运行 Rust 版本
run_rust() {
    echo -e "\n${YELLOW}Running Rust benchmark...${NC}"
    cd ./bmc-upgrade-rust
    local output=$(cargo bench --quiet 2>&1 | grep -E "Completed:|Finished")
    cd ..
    record_result "Rust" "$output"
}

# 运行 Node.js 版本
run_node() {
    echo -e "\n${YELLOW}Running Node.js benchmark...${NC}"
    cd ./bmc-upgrade-node
    local output=$(npm run bench --silent 2>&1 | tail -3)
    cd ..
    record_result "Node.js" "$output"
}

# 运行 C++ 版本
run_cpp() {
    echo -e "\n${YELLOW}Running C++ benchmark...${NC}"
    cd ./bmc-upgrade-cpp/build
    local output=$(./bench_upgrade 2>&1 | tail -3)
    cd ../..
    record_result "C++" "$output"
}

# 打印对比表格
print_summary() {
    echo -e "\n${GREEN}========================================${NC}"
    echo -e "${GREEN}  Benchmark Comparison Summary${NC}"
    echo -e "${GREEN}========================================${NC}\n"
    
    # 使用 column 命令格式化输出
    if command -v column &> /dev/null; then
        column -t -s',' "$RESULT_FILE"
    else
        cat "$RESULT_FILE"
    fi
    
    echo -e "\n${GREEN}Results saved to: ${RESULT_FILE}${NC}"
}



# 修改 record_result 函数，支持多次运行平均
record_multi_results() {
    local version=$1
    local total_completed=0
    local total_failed=0
    local total_elapsed=0
    
    for i in $(seq 1 $RUN_COUNT); do
        echo -e "  Run $i/$RUN_COUNT..."
        local output=$($2)
        local c=$(echo "$output" | grep -oP 'Completed: \K[0-9]+')
        local f=$(echo "$output" | grep -oP 'Failed: \K[0-9]+')
        local e=$(echo "$output" | grep -oP 'Elapsed: \K[0-9]+')
        
        total_completed=$((total_completed + c))
        total_failed=$((total_failed + f))
        total_elapsed=$((total_elapsed + e))
    done
    
    local avg_completed=$((total_completed / RUN_COUNT))
    local avg_failed=$((total_failed / RUN_COUNT))
    local avg_elapsed=$((total_elapsed / RUN_COUNT))
    local throughput=$(awk "BEGIN {printf \"%.2f\", $avg_completed / ($avg_elapsed / 1000)}")
    
    echo "${version},${avg_completed},${avg_failed},${avg_elapsed},${throughput}" >> "$RESULT_FILE"
    echo -e "${GREEN}✓ ${version} (avg): Completed=${avg_completed}, Failed=${avg_failed}, Elapsed=${avg_elapsed}ms${NC}"
}

# 主流程
main() {
    echo -e "${GREEN}Starting unified benchmark...${NC}"
    
    # 检查 mock server
    check_mock_server
    
    # 依次运行各版本
    run_go || echo -e "${RED}Go benchmark failed${NC}"
    run_rust || echo -e "${RED}Rust benchmark failed${NC}"
    run_node || echo -e "${RED}Node.js benchmark failed${NC}"
    run_cpp || echo -e "${RED}C++ benchmark failed${NC}"
    
    # 打印汇总
    print_summary
}

main