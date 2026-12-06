/**
 * 设备状态机
 */

const State = {
    PendingLogin: "PendingLogin",
    LoggingIn: "LoggingIn",
    PendingUpload: "PendingUpload",
    Uploading: "Uploading",
    PendingTrigger: "PendingTrigger",
    Monitoring: "Monitoring",
    PendingSwitch: "PendingSwitch",
    Switching: "Switching",
    Done: "Done",
    Failed: "Failed",
    Unreachable: "Unreachable",
};

const MAX_FAIL = 3;

class Device {
    constructor(id, addr) {
        this.id = id;
        this.addr = addr;
        this.state = State.PendingLogin;
        this.session = null;
        this.progress = 0;
        this.failCount = 0;
        this.nextRunAt = Date.now();
        this.inFlight = false;
        this.inFlightAt = Date.now();
    }

    canRun(now = Date.now()) {
        const validStates = [
            State.PendingLogin,
            State.PendingUpload,
            State.PendingTrigger,
            State.Monitoring,
            State.PendingSwitch,
        ];
        if (!validStates.includes(this.state)) return false;

        if (this.inFlight) {
            if (now - this.inFlightAt > 30000) {
                this.inFlight = false;
                this.failCount++;
                return false;
            }
            return false;
        }

        return now >= this.nextRunAt;
    }

    beginTask(now = Date.now()) {
        this.inFlight = true;
        this.inFlightAt = now;
    }

    finishTask(success, nextState, intervalMs, now = Date.now()) {
        this.inFlight = false;
        if (!success) {
            this.failCount++;
            if (this.failCount >= MAX_FAIL) {
                this.state = State.Failed;
                return;
            }
            this.nextRunAt = now + 2000;
            return;
        }
        this.failCount = 0;
        this.state = nextState;
        this.nextRunAt = now + intervalMs;
    }
}

module.exports = { Device, State };
