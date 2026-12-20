package web

import (
	"context"
	"fmt"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/registry"
	"io"
	"net/url"
	"strings"
)

// Called only after the workspace write permission check. Source descriptions
// are inert. The registry package owns validation, binding and transactions.
func (s *Server) workspaceRegistry(ctx context.Context, v url.Values) (wire.Page, int) {
	action := v.Get("action")
	fail := func(message string) (wire.Page, int) { return wire.Page{Message: message}, 422 }
	switch action {
	case "dry-run", "apply":
		c, e := registry.Import(ctx, s.Pool, strings.NewReader(v.Get("catalog")), action == "apply")
		if e != nil {
			return fail("无法导入，请检查目录格式、重复 ID 和网址")
		}
		msg := fmt.Sprintf("共 %d 条 · 新增 %d · 更新 %d · 锁定 %d · 不变 %d", c.Total, c.Added, c.Updated, c.Locked, c.Unchanged)
		if c.Batch != 0 {
			msg += fmt.Sprintf(" · 批次 %d", c.Batch)
		}
		return wire.Page{Total: c.Total, Message: msg}, 200
	case "lock", "unlock", "withdraw":
		id := strings.TrimSpace(v.Get("id"))
		if action != "withdraw" {
			var ok bool
			if e := s.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM registry_current WHERE external_id=$1)", id).Scan(&ok); e != nil || !ok {
				return fail("未找到登记 ID")
			}
		}
		if e := registry.Run(ctx, s.Pool, []string{action, id}, nil, io.Discard); e != nil {
			return fail("登记操作失败，请核对 ID 或批次")
		}
		return wire.Page{Message: "操作已完成"}, 200
	default:
		return fail("无效操作")
	}
}
