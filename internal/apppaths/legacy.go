package apppaths

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// legacyFiles 是旧版放在可执行文件同目录的用户数据文件，只读导入到数据目录。
var legacyFiles = []string{
	"config.json",
	"config.json.bak",
	"pricing.json",
	"keys.json",
	"keys.json.bak",
}

// legacyGlobs 是改名前的凭证文件，例如 fireneb-router-config-keys.json。
var legacyGlobs = []string{
	"fireneb-router-*-keys.json",
}

// legacyDirs 是旧版放在可执行文件同目录的数据子目录。
var legacyDirs = []string{
	"data",
	"logs",
}

// legacySkipSuffixes 是运行期状态文件，不参与导入（pid 文件由新实例重新写入）。
var legacySkipSuffixes = []string{".pid", ".lock"}

// LegacyDataDirs 返回旧版数据位置：可执行文件同目录（旧版把配置、凭证、
// 统计库与日志都放在安装目录里）。
func LegacyDataDirs() []string {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	abs, err := filepath.Abs(exe)
	if err != nil {
		return nil
	}
	return []string{filepath.Dir(abs)}
}

// ImportLegacy 把旧版留在可执行文件同目录的数据只读导入 target（空则用 DataDir）：
// 只在目标缺失时复制，不修改、不删除旧文件；幂等，失败不阻塞启动。
func ImportLegacy(target string) error {
	if target == "" {
		target = DataDir()
	}
	target = filepath.Clean(target)
	for _, legacy := range LegacyDataDirs() {
		if samePath(legacy, target) {
			continue
		}
		if err := importLegacyDir(legacy, target); err != nil {
			return err
		}
	}
	return nil
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if strings.EqualFold(a, b) {
		return true
	}
	// Windows 路径大小写不敏感，用 EvalSymlinks 解析后再比较一次。
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && strings.EqualFold(ra, rb)
}

func importLegacyDir(legacy, target string) error {
	if _, err := os.Stat(legacy); err != nil {
		return nil
	}
	for _, name := range legacyFiles {
		if err := copyFileIfMissing(filepath.Join(legacy, name), filepath.Join(target, name)); err != nil {
			return err
		}
	}
	for _, pattern := range legacyGlobs {
		matches, err := filepath.Glob(filepath.Join(legacy, pattern))
		if err != nil {
			continue
		}
		for _, src := range matches {
			if err := copyFileIfMissing(src, filepath.Join(target, filepath.Base(src))); err != nil {
				return err
			}
		}
	}
	for _, name := range legacyDirs {
		if err := copyMissingTree(filepath.Join(legacy, name), filepath.Join(target, name)); err != nil {
			return err
		}
	}
	return nil
}

func copyMissingTree(srcDir, dstDir string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		src := filepath.Join(srcDir, e.Name())
		dst := filepath.Join(dstDir, e.Name())
		if e.IsDir() {
			if err := copyMissingTree(src, dst); err != nil {
				return err
			}
			continue
		}
		if skipLegacyEntry(e.Name()) {
			continue
		}
		if err := copyFileIfMissing(src, dst); err != nil {
			return err
		}
	}
	return nil
}

func skipLegacyEntry(name string) bool {
	lower := strings.ToLower(name)
	for _, suffix := range legacySkipSuffixes {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

func copyFileIfMissing(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return nil
		}
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	return nil
}
