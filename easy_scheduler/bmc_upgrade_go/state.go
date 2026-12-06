package bmc_upgrade_go

// Package device 管理单台设备从登录到升级完成的状态流转。
import "time"

// State 表示设备当前所处的状态。
type State int

const (
	StatePendingLogin State = iota
	StatePendingUpload
	StatePendingTrigger
	StateMonitoring
	StatePendingSwitch
	StateDone
	StateFailed
)

// Session 是登录成功后获得的会话句柄。
type Session struct {
	Token  string
	Cookie string
}

// Device 是单台设备的完整状态，支持持久化。
type Device struct {
	ID         string
	Addr       string // BMC 地址
	State      State
	Session    *Session
	Progress   int       // 0-100
	FailCount  int       // 当前状态连续失败次数
	NextRunAt  time.Time // 下次可执行任务的时间
	InFlight   bool      // 是否有任务在途
	InFlightAt time.Time // 任务投递时间，用于兜底超时
}

// MaxFail 是同一状态允许的最大连续失败次数。
const MaxFail = 3

// CanRun 判断设备当前是否可以投递任务。
// 规则：不在途、且已到执行时间。
func (d *Device) CanRun(now time.Time) bool {
	if d.State == StateDone || d.State == StateFailed || d.State == StateUnreachable {
		return false
	}
	if d.InFlight {
		// 兜底：在途超过 30 秒视为卡死，强制释放
		if now.Sub(d.InFlightAt) > 30*time.Second {
			d.InFlight = false
			d.FailCount++
		} else {
			return false
		}
	}
	return !now.Before(d.NextRunAt)
}

// BeginTask 标记任务开始。
func (d *Device) BeginTask(now time.Time) {
	d.InFlight = true
	d.InFlightAt = now
}

// FinishTask 标记任务结束，并根据结果推进状态。
// next: 成功时要跳转到的状态；interval: 成功后下次执行的间隔。
func (d *Device) FinishTask(err error, next State, interval time.Duration, now time.Time) {
	d.InFlight = false
	if err != nil {
		d.FailCount++
		if d.FailCount >= MaxFail {
			if isUnreachable(err) {
				d.State = StateUnreachable
			} else {
				d.State = StateFailed
			}
			return
		}
		// 失败后稍作等待再重试
		d.NextRunAt = now.Add(2 * time.Second)
		return
	}
	d.FailCount = 0
	d.State = next
	d.NextRunAt = now.Add(interval)
}

// isUnreachable 区分网络不可达与业务失败。
func isUnreachable(err error) bool {
	// 实际项目中可判断 context.DeadlineExceeded、net.Error 等
	return err != nil && (err.Error() == "context deadline exceeded")
}
