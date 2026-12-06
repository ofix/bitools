/**
 * 设备调度器
 */

const { Device } = require("./device");
const { TaskPool } = require("./task_pool");

class Scheduler {
    /**
     * @param {number} workers - 并发数
     * @param {number} tickMs - 调度间隔毫秒
     * @param {Object} builder - 任务构建器，实现 login/upload/trigger/query/switch
     */
    constructor(workers, tickMs, builder) {
        this.devices = new Map();
        this.pool = new TaskPool(workers, 3000);
        this.builder = builder;
        this.tickMs = tickMs;
        this.timer = null;
    }

    addDevice(id, addr) {
        this.devices.set(id, new Device(id, addr));
    }

    start() {
        this.timer = setInterval(() => this._dispatch(), this.tickMs);
    }

    stop() {
        if (this.timer) {
            clearInterval(this.timer);
            this.timer = null;
        }
    }

    _dispatch() {
        const now = Date.now();
        for (const [, device] of this.devices) {
            if (!device.canRun(now)) continue;

            const task = this._buildTask(device);
            if (task && this.pool.submit(task)) {
                device.beginTask(now);
            }
        }
    }

    _buildTask(device) {
        const id = device.id;
        const state = device.state;
        const builder = this.builder;

        switch (state) {
            case "PendingLogin":
                return {
                    id,
                    func: () => builder.login(device),
                    apply: (tid, result, err) => {
                        const d = this.devices.get(tid);
                        if (d) {
                            if (err) d.finishTask(false, null, 0);
                            else {
                                d.session = result;
                                d.finishTask(true, "PendingUpload", 0);
                            }
                        }
                    },
                };
            case "PendingUpload":
                return {
                    id,
                    func: () => builder.upload(device),
                    apply: (tid, _, err) => {
                        const d = this.devices.get(tid);
                        if (d) d.finishTask(!err, "PendingTrigger", 0);
                    },
                };
            case "PendingTrigger":
                return {
                    id,
                    func: () => builder.trigger(device),
                    apply: (tid, _, err) => {
                        const d = this.devices.get(tid);
                        if (d) d.finishTask(!err, "Monitoring", 5000);
                    },
                };
            case "Monitoring":
                return {
                    id,
                    func: () => builder.query(device),
                    apply: (tid, progress, err) => {
                        const d = this.devices.get(tid);
                        if (d) {
                            if (err) d.finishTask(false, null, 0);
                            else {
                                d.progress = progress;
                                if (progress >= 100)
                                    d.finishTask(true, "PendingSwitch", 0);
                                else d.finishTask(true, "Monitoring", 5000);
                            }
                        }
                    },
                };
            case "PendingSwitch":
                return {
                    id,
                    func: () => builder.switch(device),
                    apply: (tid, _, err) => {
                        const d = this.devices.get(tid);
                        if (d) d.finishTask(!err, "Done", 0);
                    },
                };
            default:
                return null;
        }
    }

    snapshot() {
        return Array.from(this.devices.values());
    }
}

module.exports = { Manager };
