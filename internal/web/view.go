package web

import "html/template"

var page = template.Must(template.New("view").Parse(`<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>团队工作台</title><style>
:root{color-scheme:light;background:#f5f4ef;color:#1b231f;font:16px system-ui}body{max-width:820px;margin:32px auto;padding:0 18px}
header{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #d8ded5;padding:12px 0;margin-bottom:28px}
main,article{background:#fff;padding:22px;border-radius:12px;border:1px solid #dcdfd7;margin:12px 0}input,textarea,select,button{font:inherit;padding:8px;border:1px solid #abb7aa;border-radius:6px}textarea{display:block;width:96%;min-height:85px}button{color:white;background:#245848;cursor:pointer}label{display:block;margin:12px 0}a{color:#23584a}small{color:#48584e}pre{font:inherit;white-space:pre-wrap;overflow-wrap:anywhere}.line{display:flex;gap:8px;flex-wrap:wrap;align-items:center}
</style><body>
<header><a href="/">团队工作台</a>{{if .Actor}}<form method="post" action="/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>退出</button></form>{{end}}</header>
{{if eq .Page "login"}}<main><h1>用飞书登录</h1><p>登录后只显示你有权访问的项目和工单。</p><a href="/login">继续到飞书</a></main>{{end}}
{{if eq .Page "list"}}<main><h1>工单</h1>{{if .Projects}}
<form method="get" class="line"><select aria-label="项目" name="project">{{range .Projects}}<option value="{{.ID}}" {{if eq .ID $.Project}}selected{{end}}>{{.Name}}</option>{{end}}</select><select name="status" aria-label="状态"><option value="">全部状态</option><option value="todo" {{if eq .Status "todo"}}selected{{end}}>待处理</option><option value="in_progress" {{if eq .Status "in_progress"}}selected{{end}}>进行中</option><option value="done" {{if eq .Status "done"}}selected{{end}}>已完成</option></select><button>筛选</button><a href="/new?project={{.Project}}">手动建单</a></form>
{{else}}<p>暂无可访问项目，请联系项目负责人。</p>{{end}}
{{range .Tickets}}<article><a href="/ticket/{{.ID}}">#{{.ID}} {{.Fields.Title}}</a><br><small>{{.Fields.Priority}} · {{.Status}} · {{.Fields.Due}}</small></article>{{else}}<p>暂无工单。</p>{{end}}</main>{{end}}
{{if eq .Page "new"}}<main><h1>新工单草稿</h1><form action="/draft" method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><label>项目<select name="project" required>{{range .Projects}}<option value="{{.ID}}" {{if eq .ID $.Project}}selected{{end}}>{{.Name}}</option>{{end}}</select></label>{{template "edit" .Draft.Fields}}<button>预览工单</button></form></main>{{end}}
{{if eq .Page "draft"}}<main><h1>确认新工单</h1><p>保存草稿不会建单。所有字段完整后才可创建或追加。</p>
{{if .Missing}}<p>待补：{{range .Missing}}{{.}}　{{end}}</p>{{end}}
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}">{{template "edit" .Draft.Fields}}<button name="action" value="edit">保存草稿字段</button></form>
{{if not .Missing}}<hr><form method="post"><input type="hidden" name="revision" value="{{.Draft.Revision}}"><input type="hidden" name="csrf" value="{{.CSRF}}">{{if .Matches}}<p>同项目有相似工单：</p><select name="append">{{range .Matches}}<option value="{{.ID}}">#{{.ID}} {{.Fields.Title}}</option>{{end}}</select> <button name="action" value="append">确认追加</button>{{end}} <button name="action" value="create">确认新建</button></form>{{end}}</main>{{end}}
{{if eq .Page "ticket"}}<main><h1>#{{.Ticket.ID}} {{.Ticket.Fields.Title}}</h1><small>{{.Ticket.Fields.Priority}} · {{.Ticket.Status}} · 截止 {{.Ticket.Fields.Due}}</small><pre>{{.Ticket.Fields.Description}}</pre><h2>验收标准</h2><pre>{{.Ticket.Fields.Acceptance}}</pre>
{{if or (eq .Role "lead") (eq .Actor .Ticket.Assignee)}}<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><select name="status" aria-label="新状态"><option value="">状态不变</option><option value="todo">待处理</option><option value="in_progress">进行中</option><option value="done">完成</option></select>{{if eq .Role "lead"}} <select name="priority" aria-label="优先级"><option value="">优先级不变</option><option>P0</option><option>P1</option><option>P2</option><option>P3</option></select><label><input type="checkbox" name="change_assignee" value="yes"> 更新指派（留空为取消指派） <input name="assignee" aria-label="成员飞书 Open ID"></label>{{end}} <button>更新工单</button></form>{{end}}
<h2>变更与追加</h2>{{range .Records}}<article><small>{{.At}} · {{.Kind}} · {{.Actor}}</small><pre>{{.Text}}</pre>{{if .Source.MessageID}}<small>来源：{{.Source.Platform}} / {{.Source.MessageID}}</small>{{end}}</article>{{end}}</main>{{end}}
</body></html>
{{define "edit"}}<label>标题<input name="title" maxlength="160" value="{{.Title}}"></label><label>描述<textarea name="description" maxlength="6000">{{.Description}}</textarea></label><label>优先级（P0–P3）<input name="priority" value="{{.Priority}}"></label><label>截止日期（YYYY-MM-DD 或「不限」）<input name="due" value="{{.Due}}"></label><label>验收标准<textarea name="acceptance" maxlength="4000">{{.Acceptance}}</textarea></label>{{end}}`))
