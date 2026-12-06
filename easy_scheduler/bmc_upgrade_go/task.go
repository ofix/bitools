package bmc_upgrade_go

// State 设备状态

// Task 任务接口：只需要 Execute
type Task interface {
	Execute() (State, error) // 执行并返回下一个状态
}

// ---- 各 Task 实现 ----

type LoginTask struct {
	Device *Device
}

func (t *LoginTask) Execute() (State, error) {
	// 执行登录逻辑...
	session, err := doLogin(t.Device)
	if err != nil {
		return StatePendingLogin, err // 失败，保持当前状态
	}
	t.Device.Session = session
	return StatePendingUpload, nil
}

type UploadTask struct {
	Device *Device
}

func (t *UploadTask) Execute() (State, error) {
	err := doUpload(t.Device)
	if err != nil {
		return StatePendingUpload, err
	}
	return StatePendingTrigger, nil
}

type TriggerTask struct {
	Device *Device
}

func (t *TriggerTask) Execute() (State, error) {
	err := doTrigger(t.Device)
	if err != nil {
		return StatePendingTrigger, err
	}
	return StateMonitoring, nil
}

type MonitorTask struct {
	Device *Device
}

func (t *MonitorTask) Execute() (State, error) {
	progress, err := doQuery(t.Device)
	if err != nil {
		return StateMonitoring, err
	}
	t.Device.Progress = progress
	if progress >= 100 {
		return StatePendingSwitch, nil
	}
	return StateMonitoring, nil // 继续监控
}

type SwitchTask struct {
	Device *Device
}

func (t *SwitchTask) Execute() (State, error) {
	err := doSwitchBMC(t.Device)
	if err != nil {
		return StatePendingSwitch, err
	}
	return StateDone, nil
}

// NewTask 根据状态创建任务
func NewTask(d *Device) Task {
	switch d.State {
	case StatePendingLogin:
		return &LoginTask{Device: d}
	case StatePendingUpload:
		return &UploadTask{Device: d}
	case StatePendingTrigger:
		return &TriggerTask{Device: d}
	case StateMonitoring:
		return &MonitorTask{Device: d}
	case StatePendingSwitch:
		return &SwitchTask{Device: d}
	default:
		return nil
	}
}
