//go:build windows

package agentcfg

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// documentsDir 返回当前用户的「文档」目录，支持用户重定向（例如 D:\Data\Documents）。
//
// 如果调用方把主目录重定向到了别处（测试里的 HOME/USERPROFILE、便携环境），
// 已知文件夹仍指向真实用户的配置目录；此时跟随重定向后的主目录，
// 避免测试把快照写进真实「文档」目录。
func documentsDir(home string) string {
	if home != "" {
		if profile, err := windows.KnownFolderPath(windows.FOLDERID_Profile, 0); err == nil &&
			!strings.EqualFold(filepath.Clean(home), filepath.Clean(profile)) {
			return filepath.Join(home, "Documents")
		}
	}
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0)
	if err != nil {
		return ""
	}
	return dir
}
