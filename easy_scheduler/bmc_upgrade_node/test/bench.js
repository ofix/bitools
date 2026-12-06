/**
 * Node.js 性能测试脚本
 * 压测完整升级流程：1000 设备、50 并发
 * 用法：node test/bench.js
 */

const { Manager } = require("../src/scheduler");
const { HttpClient } = require("../src/http_client");

const NUM_DEVICES = 1000;
const WORKERS = 50;
const TICK_MS = 200;
const MOCK_ADDR = "http://127.0.0.1:8080";

const client = new HttpClient(3000, true);

// 业务实现，与 main.js 保持一致
const builder = {
    async login(device) {
        await client.doRequest({
            method: "POST",
            url: `${device.addr}/login`,
        });
        return { token: "mock", cookie: "" };
    },

    async upload(device) {
        await client.doRequest({
            method: "POST",
            url: `${device.addr}/upload`,
            headers: { Authorization: device.session.token },
        });
    },

    async trigger(device) {
        await client.doRequest({
            method: "POST",
            url: `${device.addr}/trigger`,
            headers: { Authorization: device.session.token },
        });
    },

    async query(device) {
        await client.doRequest({
            method: "GET",
            url: `${device.addr}/progress`,
            headers: { Authorization: device.session.token },
        });
        return Math.min(100, device.progress + 10);
    },

    async switch(device) {
        await client.doRequest({
            method: "POST",
            url: `${device.addr}/switch`,
            headers: { Authorization: device.session.token },
        });
    },
};

async function runBenchmark() {
    console.log(
        `Starting benchmark: ${NUM_DEVICES} devices, ${WORKERS} workers`
    );

    const mgr = new Manager(WORKERS, TICK_MS, builder);

    // 注册设备
    for (let i = 0; i < NUM_DEVICES; i++) {
        const id = `bmc-${String(i).padStart(3, "0")}`;
        mgr.addDevice(id, MOCK_ADDR);
    }

    const start = Date.now();
    mgr.start();

    // 轮询等待完成
    const timeout = 60000; // 60s
    const pollInterval = 500;

    return new Promise((resolve, reject) => {
        const timer = setInterval(() => {
            const snapshot = mgr.snapshot();
            let done = 0;
            let failed = 0;

            for (const d of snapshot) {
                if (d.state === "Done") done++;
                if (d.state === "Failed" || d.state === "Unreachable") failed++;
            }

            if (done + failed >= NUM_DEVICES) {
                clearInterval(timer);
                mgr.stop();
                const elapsed = Date.now() - start;
                console.log(
                    `Completed: ${done}, Failed: ${failed}, Elapsed: ${elapsed}ms`
                );
                resolve({ done, failed, elapsed });
            }
        }, pollInterval);

        // 超时保护
        setTimeout(() => {
            clearInterval(timer);
            mgr.stop();
            reject(new Error("Benchmark timeout"));
        }, timeout);
    });
}

// 运行测试
runBenchmark()
    .then((result) => {
        console.log("Benchmark finished:", result);
        process.exit(0);
    })
    .catch((err) => {
        console.error("Benchmark failed:", err.message);
        process.exit(1);
    });
