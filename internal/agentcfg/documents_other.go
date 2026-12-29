//go:build !windows

package agentcfg

import (
	"path/filepath"
	"strings"
)

// documentsDir 返回用户主目录下的 Documents；主目录为空时返回空串。
func documentsDir(home string) string {
	if strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, "Documents")
}
