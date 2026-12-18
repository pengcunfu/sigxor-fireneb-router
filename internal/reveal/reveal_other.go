//go:build !windows && !darwin

package reveal

import "errors"

// InFolder 在无桌面环境的平台上不可用（例如 Linux 服务器上的 serve）。
func InFolder(_ string) error {
	return errors.New("当前平台不支持在文件管理器中定位文件，请手动打开配置文件所在目录")
}
