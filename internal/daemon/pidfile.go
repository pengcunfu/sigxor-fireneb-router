package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ccproxy/internal/brand"
)

// PIDInfo 记录后台进程的 PID 与可执行文件路径，避免 PID 被系统复用后误判/误杀。
type PIDInfo struct {
	PID int
	Exe string
}

// PIDFilePath 按配置文件区分 pid 文件，放在配置文件同目录的 data 下，
// 避免同目录多个配置相互覆盖。例如 config.json → data/sigxor-router-config.pid。
func PIDFilePath(cfgPath string) string {
	return pidPathIn(brand.DataDir(cfgPath), cfgPath, brand.PIDPrefix)
}

// legacyDataPIDFilePath 返回上一版放在 data 目录下的 pid 路径（fireneb-router-*.pid）。
func legacyDataPIDFilePath(cfgPath string) string {
	return pidPathIn(brand.DataDir(cfgPath), cfgPath, brand.LegacyPIDPrefix)
}

// legacyFirenebPIDFilePath 返回更早版本放在配置文件同目录的 fireneb-router pid 路径。
func legacyFirenebPIDFilePath(cfgPath string) string {
	return pidPathIn(filepath.Dir(cfgPath), cfgPath, brand.LegacyPIDPrefix)
}

// legacyPIDFilePath 返回更早版本 ccproxy-*.pid 路径，便于 stop/status 兼容升级。
func legacyPIDFilePath(cfgPath string) string {
	return pidPathIn(filepath.Dir(cfgPath), cfgPath, brand.OlderPIDPrefix)
}

// LegacyPIDFilePaths 返回旧版 pid 文件路径（含 data 目录上一版与更早的配置目录路径），升级时用于清理。
func LegacyPIDFilePaths(cfgPath string) []string {
	return []string{
		legacyDataPIDFilePath(cfgPath),
		legacyFirenebPIDFilePath(cfgPath),
		legacyPIDFilePath(cfgPath),
	}
}

// RemoveLegacyPIDFiles 删除旧版 pid 文件。
func RemoveLegacyPIDFiles(cfgPath string) {
	for _, p := range LegacyPIDFilePaths(cfgPath) {
		_ = os.Remove(p)
	}
}

func pidPathIn(dir, cfgPath, prefix string) string {
	base := filepath.Base(cfgPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		stem = prefix
	}
	return filepath.Join(dir, prefix+"-"+stem+".pid")
}

// ResolvePIDFile 优先用 data 目录下的新版 pid，没有则回退旧版路径。
func ResolvePIDFile(cfgPath string) string {
	cur := PIDFilePath(cfgPath)
	if _, err := os.Stat(cur); err == nil {
		return cur
	}
	for _, legacy := range LegacyPIDFilePaths(cfgPath) {
		if _, err := os.Stat(legacy); err == nil {
			return legacy
		}
	}
	return cur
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
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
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

// LivingInstance 若已有存活的后台/前台实例则返回其信息。
// 本进程自己写的 pid 不算（info.PID == os.Getpid()）。
func LivingInstance(cfgPath string) (PIDInfo, bool) {
	info, err := ReadPIDFile(ResolvePIDFile(cfgPath))
	if err != nil {
		return PIDInfo{}, false
	}
	if info.PID == os.Getpid() {
		return PIDInfo{}, false
	}
	if !ProcessAlive(info) {
		return PIDInfo{}, false
	}
	return info, true
}
