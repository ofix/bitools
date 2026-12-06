/**
 * Task：任务基类 + 各状态子类
 */

const { State } = require("./device");

// 任务基类
class Task {
    constructor(device) {
        this.device = device;
    }

    // 子类必须实现
    async execute() {
        throw new Error("Not implemented");
    }

    // 子类必须实现：成功后进入哪个状态
    nextState() {
        throw new Error("Not implemented");
    }

    // 子类可选覆盖：失败后的状态
    failState() {
        return State.FAILED;
    }

    // 子类可选覆盖：重试间隔（ms）
    retryInterval() {
        return 1000;
    }

    // 子类可选覆盖：成功后的间隔（ms）
    successInterval() {
        return 0;
    }

    // 统一的结果处理
    apply(result, success) {
        if (success) {
            this.device.finishTask(
                true,
                this.nextState(),
                this.successInterval()
            );
            this.onSuccess(result);
        } else {
            const failState = this.failState();
            this.device.finishTask(false, failState, this.retryInterval());
            this.onFail(result);
        }
    }

    onSuccess(result) {}
    onFail(error) {}
}

// 登录任务
class LoginTask extends Task {
    constructor(device, builder) {
        super(device);
        this.builder = builder;
    }

    async execute() {
        return await this.builder.login(this.device);
    }

    nextState() {
        return State.PENDING_UPLOAD;
    }

    failState() {
        return State.PENDING_LOGIN; // 失败后仍停留在登录
    }

    onSuccess(session) {
        this.device.session = session;
    }
}

// 上传任务
class UploadTask extends Task {
    constructor(device, builder) {
        super(device);
        this.builder = builder;
    }

    async execute() {
        await this.builder.upload(this.device);
        return "ok";
    }

    nextState() {
        return State.PENDING_TRIGGER;
    }
}

// 触发任务
class TriggerTask extends Task {
    constructor(device, builder) {
        super(device);
        this.builder = builder;
    }

    async execute() {
        await this.builder.trigger(this.device);
        return "ok";
    }

    nextState() {
        return State.MONITORING;
    }

    successInterval() {
        return 1000; // 触发后等 1s 再查询
    }
}

// 监控任务
class MonitorTask extends Task {
    constructor(device, builder) {
        super(device);
        this.builder = builder;
    }

    async execute() {
        return await this.builder.query(this.device);
    }

    nextState() {
        return this.device.progress >= 100
            ? State.PENDING_SWITCH
            : State.MONITORING;
    }

    successInterval() {
        return 1000;
    }

    retryInterval() {
        return 2000;
    }

    onSuccess(progress) {
        this.device.progress = progress;
    }
}

// 切换任务
class SwitchTask extends Task {
    constructor(device, builder) {
        super(device);
        this.builder = builder;
    }

    async execute() {
        await this.builder.switchBmc(this.device);
        return "ok";
    }

    nextState() {
        return State.DONE;
    }
}

// 状态 → 任务类映射
const TASK_MAP = {
    [State.PENDING_LOGIN]: LoginTask,
    [State.PENDING_UPLOAD]: UploadTask,
    [State.PENDING_TRIGGER]: TriggerTask,
    [State.MONITORING]: MonitorTask,
    [State.PENDING_SWITCH]: SwitchTask,
};

/**
 * 根据设备状态创建对应任务
 */
function createTask(device, builder) {
    const TaskClass = TASK_MAP[device.state];
    if (!TaskClass) return null;
    return new TaskClass(device, builder);
}

module.exports = {
    Task,
    LoginTask,
    UploadTask,
    TriggerTask,
    MonitorTask,
    SwitchTask,
    createTask,
};
