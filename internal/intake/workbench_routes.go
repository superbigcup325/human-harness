package intake

import (
	"context"
	"errors"
	"sort"
	"strings"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/workbenchapi"
)

// ProjectBinding is operator-owned; it is never serialized to the model or
// accepted from a chat command. Only ID, Name and Description are user-facing.
type ProjectBinding struct {
	ID, Name, Description, RemoteID, RouteTag string
	Provider                                  workbenchapi.Reader
}

type projectDirectory struct {
	ordered []ProjectBinding
	byID    map[string]ProjectBinding
	cursor  scopedCursors
}

// NewRoutedWorkbench does not connect to a provider. Authorization remains
// dynamic even though service addresses and project bindings are fixed at startup.
func NewRoutedWorkbench(appID, key string, bindings []ProjectBinding) (*WorkbenchQueries, error) {
	if len(key) < 32 {
		return nil, errors.New("workbench cursors require a session key of at least 32 bytes")
	}
	d := &projectDirectory{ordered: append([]ProjectBinding(nil), bindings...), byID: make(map[string]ProjectBinding, len(bindings)), cursor: scopedCursors{[]byte(key)}}
	for _, b := range d.ordered {
		if b.ID == "" || b.RemoteID == "" || b.Provider == nil || b.RouteTag == "" {
			return nil, errors.New("incomplete workbench project binding")
		}
		if _, ok := d.byID[b.ID]; ok {
			return nil, errors.New("duplicate workbench project binding")
		}
		d.byID[b.ID] = b
	}
	sort.Slice(d.ordered, func(i, j int) bool { return d.ordered[i].ID < d.ordered[j].ID })
	return &WorkbenchQueries{AppID: appID, directory: d}, nil
}

// The host matches literal local IDs and display names, not descriptions or
// remote IDs. ASCII token boundaries avoid selecting "ops" in "devops".
func matchesProject(text string, p ProjectBinding) bool {
	return containsName(text, p.ID) || containsName(text, p.Name)
}
func nameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}
func containsName(text, name string) bool {
	if name == "" {
		return false
	}
	text = strings.ToLower(text)
	name = strings.ToLower(name)
	for pos := 0; pos < len(text); {
		i := strings.Index(text[pos:], name)
		if i < 0 {
			return false
		}
		i += pos
		j := i + len(name)
		if (!nameByte(name[0]) || i == 0 || !nameByte(text[i-1])) && (!nameByte(name[len(name)-1]) || j == len(text) || !nameByte(text[j])) {
			return true
		}
		pos = i + 1
	}
	return false
}

func catalog(title string, rows []ProjectBinding) string {
	lines := []string{title}
	for _, p := range rows {
		line := p.ID + " · " + p.Name
		if p.Description != "" {
			line += " · " + p.Description
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

const noQueryProject = "没有可用于这次查询的项目。发送 /projects 查看你可访问的项目。"
const accessUnknown = "暂时无法确认项目权限，请稍后重试。"

// routedQuery runs only after the common DM/tenant guard. An explicit local ID
// requires just that project's live role check, independent of other services.
func (b *Bot) routedQuery(ctx context.Context, m feishu.Message, args []string, hint string) string {
	q := b.Queries
	d := q.directory
	command := args[0]
	op := workbenchapi.Operation(command[1:])
	subject := workbenchapi.Subject{Tenant: m.TenantKey, AppID: q.AppID, OpenID: m.SenderOpenID}
	var chosen ProjectBinding
	var page string
	if len(args) > 3 {
		return "用法：" + command + " [项目ID] [上一页返回的游标]"
	}
	if len(args) >= 2 {
		p, ok := d.byID[args[1]]
		if !ok {
			return noQueryProject
		}
		if _, err := b.Core.Role(ctx, p.ID, m.SenderOpenID); err != nil {
			if errors.Is(err, core.ErrDenied) {
				return noQueryProject
			}
			return accessUnknown
		}
		chosen = p
		if len(args) == 3 {
			page = args[2]
		}
	} else {
		var visible, matches []ProjectBinding
		for _, p := range d.ordered {
			if _, err := b.Core.Role(ctx, p.ID, m.SenderOpenID); err != nil {
				if errors.Is(err, core.ErrDenied) {
					continue
				}
				return accessUnknown
			}
			visible = append(visible, p)
			if hint != "" && matchesProject(hint, p) {
				matches = append(matches, p)
			}
		}
		switch {
		case len(visible) == 0:
			return noQueryProject
		case len(matches) > 1:
			return catalog("提到了多个项目，请指定 "+command+" 项目ID：", matches)
		case len(matches) == 1:
			chosen = matches[0]
		case op == workbenchapi.Projects:
			return catalog("可访问且已绑定工作台的项目：", visible)
		case hint != "" && len(visible) == 1:
			// A classifier identifies the action, not its scope. An unmatched name
			// could be a typo, a local-only project, or an inaccessible one.
			return catalog("未识别到明确的项目。如果要查这个项目，请发送 "+command+" "+visible[0].ID+"：", visible)
		case len(visible) > 1:
			return catalog("要查哪个项目？请发送 "+command+" 项目ID：", visible)
		default:
			chosen = visible[0]
		}
	}
	scope := pageScope(subject, op, chosen)
	raw := ""
	if page != "" {
		var ok bool
		raw, ok = d.cursor.open(scope, page)
		if !ok {
			return "这个分页游标不适用于当前查询，请发送 " + command + " " + chosen.ID + " 从第一页重新查询。"
		}
	}
	result, err := chosen.Provider.Query(ctx, op, workbenchapi.Request{Subject: subject, ProjectIDs: []string{chosen.RemoteID}, Cursor: raw, Limit: workbenchapi.PageSize})
	cmd := command + " " + chosen.ID
	if err != nil {
		return workbenchQueryFailure(cmd, page != "", err)
	}
	if result.Next != "" {
		result.Next = d.cursor.seal(scope, result.Next)
	}
	return renderWorkbenchPage(op, result, cmd, chosen.ID)
}
