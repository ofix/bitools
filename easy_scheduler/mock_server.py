#!/usr/bin/env python3
"""
模拟 BMC 服务器：模拟登录、上传、触发、查询进度、切换的完整流程。
支持配置延迟、失败率、超时概率，用于压测。
"""

import http.server
import json
import random
import threading
import time
import sys

# 配置参数（可通过命令行或环境变量调整）
CONFIG = {
    "login_delay": (0.05, 0.2),      # 登录延迟范围（秒）
    "upload_delay": (0.1, 0.5),      # 上传延迟
    "trigger_delay": (0.05, 0.15),   # 触发延迟
    "query_delay": (0.02, 0.08),     # 查询延迟
    "switch_delay": (0.1, 0.3),      # 切换延迟
    "timeout_prob": 0.02,            # 超时概率（2%）
    "timeout_duration": 5.0,         # 超时持续时间
    "fail_prob": 0.01,               # 业务失败概率（1%）
    "progress_step": (5, 15),        # 每次查询进度增量
}

class BMCHandler(http.server.BaseHTTPRequestHandler):
    # 用类变量存储会话状态（简单模拟）
    sessions = {}
    progress = {}
    lock = threading.Lock()

    def log_message(self, format, *args):
        pass  # 关闭默认日志，避免刷屏

    def _delay(self, key):
        """模拟网络延迟"""
        lo, hi = CONFIG[key]
        time.sleep(random.uniform(lo, hi))

    def _maybe_timeout(self):
        """按概率模拟超时"""
        if random.random() < CONFIG["timeout_prob"]:
            time.sleep(CONFIG["timeout_duration"])
            return True
        return False

    def _maybe_fail(self):
        """按概率模拟业务失败"""
        return random.random() < CONFIG["fail_prob"]

    def do_POST(self):
        path = self.path

        if path == "/login":
            self._delay("login_delay")
            if self._maybe_timeout() or self._maybe_fail():
                self.send_response(500)
                self.end_headers()
                return
            token = f"token-{random.randint(10000, 99999)}"
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps({"token": token}).encode())

        elif path == "/upload":
            self._delay("upload_delay")
            if self._maybe_timeout() or self._maybe_fail():
                self.send_response(500)
                self.end_headers()
                return
            self.send_response(200)
            self.end_headers()

        elif path == "/trigger":
            self._delay("trigger_delay")
            if self._maybe_timeout() or self._maybe_fail():
                self.send_response(500)
                self.end_headers()
                return
            # 初始化进度
            client = self.client_address[0]
            with BMCHandler.lock:
                BMCHandler.progress[client] = 0
            self.send_response(200)
            self.end_headers()

        elif path == "/switch":
            self._delay("switch_delay")
            if self._maybe_timeout() or self._maybe_fail():
                self.send_response(500)
                self.end_headers()
                return
            self.send_response(200)
            self.end_headers()

        else:
            self.send_response(404)
            self.end_headers()

    def do_GET(self):
        if self.path == "/progress":
            self._delay("query_delay")
            if self._maybe_timeout():
                self.send_response(500)
                self.end_headers()
                return
            client = self.client_address[0]
            with BMCHandler.lock:
                cur = BMCHandler.progress.get(client, 0)
                step_lo, step_hi = CONFIG["progress_step"]
                new_val = min(100, cur + random.randint(step_lo, step_hi))
                BMCHandler.progress[client] = new_val
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps({"progress": new_val}).encode())
        else:
            self.send_response(404)
            self.end_headers()

def run_server(port=8080):
    server = http.server.ThreadingHTTPServer(("0.0.0.0", port), BMCHandler)
    print(f"Mock BMC server running on port {port}")
    print(f"Config: {json.dumps(CONFIG, indent=2)}")
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\nShutting down...")
        server.shutdown()

if __name__ == "__main__":
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 8080
    run_server(port)