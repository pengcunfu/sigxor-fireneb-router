//go:build !windows

package apppaths

import (
	"os"
	"path/filepath"
	"strings"
)

// DocumentsDir 返回用户主目录下的 Documents；主目录为空时返回空串。
func DocumentsDir(home string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil || home == "" {
			return ""
		}
	}
	return filepath.Join(home, "Documents")
}
