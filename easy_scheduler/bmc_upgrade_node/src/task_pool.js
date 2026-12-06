/**
 * 异步任务池：限制并发数，支持超时
 */

class TaskPool {
    /**
     * @param {number} concurrency - 最大并发数
     * @param {number} taskTimeout - 单任务超时毫秒
     */
    constructor(concurrency = 50, taskTimeout = 3000) {
        this.concurrency = concurrency;
        this.taskTimeout = taskTimeout;
        this.active = 0;
        this.queue = [];
    }

    /**
     * 投递任务
     * @param {Object} task - { id, func, apply }
     *   func: () => Promise<any>
     *   apply: (id, result, error) => void
     * @returns {boolean} 是否成功投递
     */
    submit(task) {
        this.queue.push(task);
        this._process();
        return true;
    }

    _process() {
        while (this.active < this.concurrency && this.queue.length > 0) {
            const task = this.queue.shift();
            this.active++;

            const timeoutPromise = new Promise((_, reject) =>
                setTimeout(
                    () => reject(new Error("Task timeout")),
                    this.taskTimeout
                )
            );

            Promise.race([task.func(), timeoutPromise])
                .then((result) => {
                    if (task.apply) task.apply(task.id, result, null);
                })
                .catch((err) => {
                    if (task.apply) task.apply(task.id, null, err);
                })
                .finally(() => {
                    this.active--;
                    this._process();
                });
        }
    }

    get activeCount() {
        return this.active;
    }
}

module.exports = { TaskPool };
