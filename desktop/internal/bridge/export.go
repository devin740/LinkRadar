package bridge

import (
	"context"
	"errors"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var archivePattern = regexp.MustCompile(`^linkradar-\d{8}T\d{6}Z(-[a-z]+)?\.dump$`)
var samplePattern = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

func (s *Service) SaveArchive(ctx context.Context, epoch, kind, name string) error {
	filename := name
	switch {
	case kind == "backup" && archivePattern.MatchString(name):
	case kind == "sample" && samplePattern.MatchString(name):
		filename = "sample-" + name + ".txt"
	default:
		return errors.New("文件名无效")
	}
	c, ctx, done, err := s.borrow(ctx, epoch)
	if err != nil {
		return err
	}
	defer done()
	target, err := s.PickDestination(filename)
	if err != nil || target == "" {
		return errors.New("已取消导出")
	}
	if kind == "sample" && !strings.EqualFold(filepath.Ext(target), ".txt") {
		return errors.New("原始样本只允许导出为纯文本")
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("请选择尚不存在的文件名")
	}
	err = c.Download(ctx, kind, name, f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(target)
		return err
	}
	return nil
}

// ExportBackup offers only the latest manually created archive of the active local library.
func (s *Service) ExportBackup(ctx context.Context, epoch string) error {
	current, e := s.GetCapabilities(ctx, epoch)
	if e != nil {
		return e
	}
	if !current.Local {
		return errors.New("仅支持导出本机备份")
	}
	root, e := platform.Root()
	if e != nil {
		return e
	}
	paths, e := platform.Instance(root, current.Instance)
	if e != nil {
		return e
	}
	dir := filepath.Join(paths.Dir, "backups")
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	latest := ""
	for _, entry := range entries {
		n := entry.Name()
		if entry.Type().IsRegular() && strings.HasPrefix(n, "linkradar-") && strings.HasSuffix(n, "-manual.dump") {
			latest = n
		}
	}
	if latest == "" {
		return errors.New("暂无手动备份，请先在任务页确认备份成功")
	}
	from, e := os.OpenInRoot(dir, latest)
	if e != nil {
		return e
	}
	defer from.Close()
	dst, e := s.PickDestination(latest)
	if e != nil || dst == "" {
		return errors.New("已取消导出")
	}
	f, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return errors.New("请选择尚不存在的文件名")
	}
	_, e = io.Copy(f, from)
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		os.Remove(dst)
		return errors.New("导出失败，请检查可用空间")
	}
	return nil
}
