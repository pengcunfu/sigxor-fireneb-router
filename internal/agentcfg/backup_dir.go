package agentcfg

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pengcunfu/sigxor-router/internal/apppaths"
	"github.com/pengcunfu/sigxor-router/internal/brand"
)

// backupRoot 返回配置快照的根目录：优先 BackupDir，其次用户「文档」目录下的
// FNSoftware\SigxorRouter\agent-backup，不再放进用户主目录。
// 旧快照目录（文档\SigxorRouter、文档\FirenebRouter 与用户主目录
// .fireneb-router）会在首次访问时只读导入，不修改、不删除旧目录。
func backupRoot(opts SetupOptions) string {
	if dir := strings.TrimSpace(opts.BackupDir); dir != "" {
		return dir
	}
	docs := apppaths.DocumentsDir(opts.Home)
	if docs == "" {
		// 取不到文档目录时退回用户主目录，保证还原功能仍可用。
		return filepath.Join(opts.Home, ".sigxor-router", "agent-backup")
	}
	dir := filepath.Join(docs, apppaths.VendorDirName, brand.Binary, "agent-backup")
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		for _, legacy := range legacyBackupRoots(opts) {
			if _, err := os.Stat(legacy); err != nil {
				continue
			}
			if err := importDir(legacy, dir); err == nil {
				break
			}
		}
	}
	return dir
}

// legacyBackupRoots 是旧快照根目录：迁入文档\FNSoftware 之前的
// 文档\SigxorRouter\agent-backup、改名前的文档\FirenebRouter\agent-backup
// 与更早的用户主目录 .fireneb-router\agent-backup，按从新到旧排列。
func legacyBackupRoots(opts SetupOptions) []string {
	var roots []string
	if docs := apppaths.DocumentsDir(opts.Home); docs != "" {
		roots = append(roots,
			filepath.Join(docs, brand.Binary, "agent-backup"),
			filepath.Join(docs, "FirenebRouter", "agent-backup"),
		)
	}
	if opts.Home != "" {
		roots = append(roots, filepath.Join(opts.Home, ".fireneb-router", "agent-backup"))
	}
	return roots
}

// importDir 把旧目录只读复制到新位置：不移动、不删除源目录，已存在的目标
// 文件不覆盖，重复调用保持幂等。
func importDir(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	return copyTree(src, dst)
}

// copyTree 递归复制目录，跳过目标中已存在的文件。
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if _, err := os.Stat(target); err == nil {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
}
