# 先启动 mock server

python3 mock_bmc.py 8080

# 运行压测

cd bmc-upgrade-node
npm run bench
