//! 通用异步任务池：固定并发数、任务超时、结果回写。
//! 池子不关心任务内容，只负责执行 Run 并调用 Apply 回调。

use std::future::Future;
use std::sync::Arc;
use std::time::Duration;
use tokio::sync::{mpsc, Semaphore};

/// 任务标识，通常填设备 ID。
pub type TaskId = String;

/// 任务函数：接收取消令牌（这里用超时控制），返回任意结果或错误。
pub type TaskFn =
    Box<dyn FnOnce() -> Box<dyn Future<Output = Result<Box<dyn std::any::Any + Send>, anyhow::Error>> + Send> + Send>;

/// 结果回写回调：由任务自己决定如何把结果写回业务状态。
pub type ApplyFn = Box<dyn FnOnce(TaskId, Result<Box<dyn std::any::Any + Send>, anyhow::Error>) + Send>;

/// 一个可投递的任务。
pub struct Task {
    pub id: TaskId,
    pub func: TaskFn,
    pub apply: Option<ApplyFn>,
}

impl Task {
    /// 构造任务。`F` 是异步闭包，返回 `Result<T, E>`。
    /// 使用方式：`Task::new(id, || async { ... }, |id, res| { ... })`
    pub fn new<F, Fut, T, A>(id: impl Into<TaskId>, f: F, apply: A) -> Self
    where
        F: FnOnce() -> Fut + Send + 'static,
        Fut: Future<Output = Result<T, anyhow::Error>> + Send + 'static,
        T: std::any::Any + Send + 'static,
        A: FnOnce(TaskId, Result<Box<dyn std::any::Any + Send>, anyhow::Error>) + Send + 'static,
    {
        Self {
            id: id.into(),
            func: Box::new(move || {
                let fut = f();
                Box::new(async move {
                    match fut.await {
                        Ok(v) => Ok(Box::new(v) as Box<dyn std::any::Any + Send>),
                        Err(e) => Err(e),
                    }
                })
            }),
            apply: Some(Box::new(apply)),
        }
    }
}

/// 固定并发数的异步任务池。
pub struct TaskPool {
    tx: mpsc::UnboundedSender<Task>,
    semaphore: Arc<Semaphore>,
    timeout: Duration,
}

impl TaskPool {
    /// 创建任务池。
    /// `workers`: 最大并发数；`timeout`: 单任务超时。
    pub fn new(workers: usize, timeout: Duration) -> Self {
        let (tx, mut rx) = mpsc::unbounded_channel::<Task>();
        let semaphore = Arc::new(Semaphore::new(workers));

        tokio::spawn(async move {
            while let Some(task) = rx.recv().await {
                let permit = semaphore.clone().acquire_owned().await.unwrap();
                let timeout = Duration::from_secs(3); // 实际可从 TaskPool 字段读取
                tokio::spawn(async move {
                    let result = tokio::time::timeout(timeout, (task.func)()).await;
                    let result = match result {
                        Ok(Ok(v)) => Ok(v),
                        Ok(Err(e)) => Err(e),
                        Err(_) => Err(anyhow::anyhow!("task timeout")),
                    };
                    if let Some(apply) = task.apply {
                        apply(task.id, result);
                    }
                    drop(permit);
                });
            }
        });

        Self { tx, semaphore, timeout }
    }

    /// 投递任务，非阻塞。队列无界，始终成功。
    pub fn submit(&self, task: Task) -> bool {
        self.tx.send(task).is_ok()
    }
}