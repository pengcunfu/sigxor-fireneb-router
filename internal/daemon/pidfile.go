package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// PIDInfo 记录后台进程的 PID 与可执行文件路径，避免 PID 被系统复用后误判/误杀。
type PIDInfo struct {
	PID int
	Exe string
}

// PIDFilePath 按配置文件区分 pid 文件，避免同目录多个配置相互覆盖。
// 例如 config.json → ccproxy-config.pid，prod.json → ccproxy-prod.pid。
func PIDFilePath(cfgPath string) string {
	base := filepath.Base(cfgPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		stem = "ccproxy"
	}
	return filepath.Join(filepath.Dir(cfgPath), "ccproxy-"+stem+".pid")
}

// ReadPIDFile 读取 pid 文件。
func ReadPIDFile(path string) (PIDInfo, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return PIDInfo{}, err
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	pid, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || pid <= 0 {
		return PIDInfo{}, fmt.Errorf("pid 文件内容无效: %s", path)
	}
	info := PIDInfo{PID: pid}
	if len(lines) > 1 {
		info.Exe = strings.TrimSpace(lines[1])
	}
	return info, nil
}

// WritePIDFile 写入 pid 文件，同时记下可执行文件路径。
func WritePIDFile(path string, pid int) error {
	exe, _ := os.Executable()
	if exe != "" {
		if abs, err := filepath.Abs(exe); err == nil {
			exe = abs
		}
	}
	return os.WriteFile(path, fmt.Appendf(nil, "%d\n%s\n", pid, exe), 0o644)
}

// RemovePIDFileIfMatches 只删除属于该 PID 的 pid 文件。
func RemovePIDFileIfMatches(path string, pid int) {
	if info, err := ReadPIDFile(path); err == nil && info.PID == pid {
		_ = os.Remove(path)
	}
}
