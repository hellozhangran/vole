package shell

// NewShell 只给测试用：不开窗口，用自定义 post 构造外壳。
var NewShell = newShell

// CloseShell 只给测试用：走和 Cmd+Q（OnBeforeQuit）同一条关闭路径。
var CloseShell = (*Shell).close

// OnReport 只给测试用：收下一轮失控进程巡检结果。
var OnReport = (*Shell).onReport

// SetNotify 只给测试用：替换发系统通知。
func (s *Shell) SetNotify(fn func(id, title, body string)) { s.notify = fn }

// NotificationPID 只给测试用。
var NotificationPID = notificationPID
