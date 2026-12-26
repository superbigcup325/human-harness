package intake

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/richtext"
	"team-workbench-bot/internal/workbenchapi"
)

// WorkbenchQueries is optional. It has no draft, ticket, model or sender access.
type WorkbenchQueries struct {
	Provider   workbenchapi.Reader
	AppID      string
	ProjectIDs []string
	directory  *projectDirectory
}

// queryWorkbench consumes only these two reserved commands; it never falls
// through to draft creation or model extraction, even on malformed input.
func (b *Bot) queryWorkbench(ctx context.Context, m feishu.Message, forced bool) (bool, error) {
	return b.queryWorkbenchIntent(ctx, m, forced, "")
}

func (b *Bot) queryWorkbenchIntent(ctx context.Context, m feishu.Message, forced bool, hint string) (bool, error) {
	args := strings.Fields(m.Text)
	if len(args) == 0 || args[0] != "/projects" && args[0] != "/work" {
		return false, nil
	}
	if forced {
		return true, nil
	} // Reactions are not direct query commands.
	send := func(s string) (bool, error) {
		if strings.Contains(s, "\n") {
			return true, b.sendRich(ctx, m.ChatID, richtext.Headed(s))
		}
		return true, b.IM.SendText(ctx, m.ChatID, s)
	}
	switch m.ChatType {
	case "group":
		if p, ok := b.Core.ProjectForChat(m.ChatID); ok {
			if _, e := b.Core.Role(ctx, p.ID, m.SenderOpenID); e == nil {
				return send("项目和个人工作查询只在与 Bot 的私聊中提供。")
			}
		}
		return true, nil
	case "p2p":
	default:
		return true, nil
	}
	if b.Queries == nil {
		return send("尚未接入工作台查询服务。")
	}
	q := b.Queries
	if q.directory != nil {
		return send(b.routedQuery(ctx, m, args, hint))
	}
	cursor := ""
	if len(args) > 2 || len(args) == 2 && !workbenchapi.ValidCursor(args[1]) {
		return send("用法：" + args[0] + " [上一页返回的游标]")
	}
	if len(args) == 2 {
		cursor = args[1]
	}
	// Check membership on every page and never send denied project IDs upstream.
	scope := []string{}
	for _, id := range q.ProjectIDs {
		_, e := b.Core.Role(ctx, id, m.SenderOpenID)
		if errors.Is(e, core.ErrDenied) {
			continue
		}
		if e != nil {
			return send("暂时无法确认项目权限，请稍后重试。")
		}
		scope = append(scope, id)
	}
	if len(scope) == 0 {
		return send("你没有已接入工作台的可访问项目。")
	}
	op := workbenchapi.Operation(args[0][1:])
	p, e := q.Provider.Query(ctx, op, workbenchapi.Request{Subject: workbenchapi.Subject{Tenant: m.TenantKey, AppID: q.AppID, OpenID: m.SenderOpenID}, ProjectIDs: scope, Cursor: cursor, Limit: workbenchapi.PageSize})
	if e != nil {
		return send(workbenchQueryFailure(args[0], cursor != "", e))
	}
	return send(renderWorkbenchPage(op, p, args[0], ""))
}

func renderWorkbenchPage(op workbenchapi.Operation, p workbenchapi.Result, command, localID string) string {
	lines := []string{}
	if op == workbenchapi.Projects {
		for _, x := range p.Projects {
			if localID != "" {
				x.ID = localID
			}
			lines = append(lines, fmt.Sprintf("%s · %s", x.ID, x.Name))
		}
		if len(lines) == 0 {
			return "没有可查看的项目。"
		}
		lines = append([]string{"可查看的项目："}, lines...)
	} else {
		labels := map[string]string{"todo": "待处理", "in_progress": "进行中", "done": "已完成"}
		for _, x := range p.Work {
			if localID != "" {
				x.Project = localID
			}
			lines = append(lines, fmt.Sprintf("[%s] %s · %s · %s", x.Project, x.ID, x.Title, labels[x.Status]))
		}
		if len(lines) == 0 {
			return "没有指派给你的工作。"
		}
		lines = append([]string{"指派给你的工作："}, lines...)
	}
	if p.Next != "" {
		lines = append(lines, "下一页："+command+" "+p.Next)
	}
	return strings.Join(lines, "\n")
}

// workbenchQueryFailure translates trusted categories, never the provider body.
func workbenchQueryFailure(command string, paginated bool, err error) string {
	switch workbenchapi.ClassifyFailure(err) {
	case workbenchapi.FailureQuery:
		if paginated {
			return "这个分页游标已不可用，请直接发送 " + command + " 从第一页重新查询。"
		}
		return "工作台无法处理这次查询，请联系管理员检查接入配置。"
	case workbenchapi.FailureCredentials:
		return "工作台接入凭据未通过验证，请联系管理员检查配置。"
	case workbenchapi.FailureForbidden:
		return "工作台拒绝了本次访问，请联系管理员检查账号映射和项目权限。"
	case workbenchapi.FailureRateLimited:
		return "工作台查询过于频繁，请稍等再试，不必重复发送。"
	case workbenchapi.FailureProtocol:
		return "工作台响应不符合接口约定，请联系管理员检查接入。"
	default:
		return "工作台暂时无法返回查询结果，请稍后重试。"
	}
}
