python3 mock_bmc.py 8080

chmod +x run_bench.sh
./run_bench.sh

# 1. 启动 mock server（终端 1）

python3 mock_bmc.py 8080

# 2. 运行汇总脚本（终端 2）

chmod +x run_all_bench.sh
./run_all_bench.sh
