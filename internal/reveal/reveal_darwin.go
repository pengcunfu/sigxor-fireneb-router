//go:build darwin

package reveal

import (
	"fmt"
	"os/exec"
)

// InFolder 用 Finder 打开并选中该文件（open -R）。
func InFolder(path string) error {
	abs := absPath(path)
	if abs == "" {
		return fmt.Errorf("文件路径为空")
	}
	return exec.Command("open", "-R", abs).Start()
}
