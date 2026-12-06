/**
 * 业务入口：极简实现
 */

const { Manager } = require("./src/scheduler");
const { HttpClient } = require("./src/http_client");

const client = new HttpClient(3000, true);

const builder = {
    async login(device) {
        const resp = await client.doRequest({
            method: "POST",
            url: `${device.addr}/login`,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ user: "admin", pass: "admin" }),
        });
        return {
            token: "mock-token",
            cookie: resp.headers?.["set-cookie"] || "",
        };
    },

    async upload(device) {
        await client.doRequest({
            method: "POST",
            url: `${device.addr}/upload`,
            headers: {
                Authorization: `Bearer ${device.session?.token || ""}`,
                "Content-Type": "application/octet-stream",
            },
            body: Buffer.from("firmware-data"),
        });
    },

    async trigger(device) {
        await client.doRequest({
            method: "POST",
            url: `${device.addr}/trigger`,
            headers: {
                Authorization: `Bearer ${device.session?.token || ""}`,
            },
        });
    },

    async query(device) {
        const resp = await client.doRequest({
            method: "GET",
            url: `${device.addr}/progress`,
            headers: {
                Authorization: `Bearer ${device.session?.token || ""}`,
            },
        });
        const data = JSON.parse(resp.body || "{}");
        return data.progress || 0;
    },

    async switchBmc(device) {
        await client.doRequest({
            method: "POST",
            url: `${device.addr}/switch`,
            headers: {
                Authorization: `Bearer ${device.session?.token || ""}`,
            },
        });
    },
};

// 创建调度器
const manager = new Manager(50, 200, builder);

// 注册设备
const NUM_DEVICES = 1000;
for (let i = 0; i < NUM_DEVICES; i++) {
    const id = `bmc-${String(i).padStart(3, "0")}`;
    manager.addDevice(id, "http://127.0.0.1:8080");
}

// 启动调度
manager.run();

// 定时打印进度
const timer = setInterval(() => {
    const snapshot = manager.snapshot();
    const done = snapshot.filter((d) => d.state === "done").length;
    const failed = snapshot.filter((d) => d.state === "failed").length;
    const inProgress = snapshot.filter(
        (d) =>
            d.state !== "pending_login" &&
            d.state !== "done" &&
            d.state !== "failed"
    ).length;

    console.log(
        `[进度] 完成: ${done}/${NUM_DEVICES}, 进行中: ${inProgress}, 失败: ${failed}`
    );

    if (done + failed >= NUM_DEVICES) {
        console.log("[完成] 所有设备处理完毕");
        clearInterval(timer);
        manager.stop();
    }
}, 500);
