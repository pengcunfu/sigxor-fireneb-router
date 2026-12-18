// Package reveal 在系统文件管理器中定位一个文件。
//
// 面板「设置」页的「打开配置文件位置」按钮用它把 config.json 显示出来，
// 具体实现按平台拆到各自的构建标签文件里。
package reveal

import (
	"os"
	"path/filepath"
)

// absPath 返回绝对路径；解析失败时退回原路径，调用方不必再判断。
func absPath(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

// exists 判断文件是否存在，用于决定是「选中文件」还是「打开所在目录」。
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
