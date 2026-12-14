export const statuses = ["todo", "in_progress", "done"] as const;
export type Status = typeof statuses[number];
export const statusName: Record<Status, string> = {todo:"待处理",in_progress:"进行中",done:"已完成"};
export const priorities = ["P0","P1","P2","P3"] as const;
export type Fields = {title:string;description:string;priority:string;due:string;acceptance:string};
export type Project = {id:string;name:string};
export type Ticket = {id:number;project:string;owner:string;assignee:string;status:Status;fields:Fields;created:string};
export type Session = {actor:string;csrf:string;projects:Project[];defaultProject:string};
export type Draft = {id:string;project?:string;projectId?:string;projectID?:string;fields:Fields;revision:number;ticketId?:number};
export type History = {kind:string;actor:string;at:string;text:string};
export type Detail = {ticket:Ticket;records:History[];role:string};
export type DraftInfo = {draft:Draft;matches:Ticket[];missing:string[]};
export const vacant:Fields = {title:"",description:"",priority:"",due:"",acceptance:""};

const fa = (title:string,description:string,priority:string,due:string,acceptance:string):Fields => ({title,description,priority,due,acceptance});
const t = (id:number, project:string, status:Status, assignee:string, fields:Fields):Ticket => ({id,project,owner:"林遥",assignee,status,fields,created:"2026-12-14T07:24:00+08:00"});
export const sample:Ticket[] = [
  t(108,"product","todo","林遥",fa("修复大图导出时的进度提示","导出较大的图纸时，进度停在 0%，用户以为操作没有响应。为耗时阶段补上准确的提示，并允许用户在等待时返回。","P1","2026-12-18","选择 104 × 104 的图纸后点击导出，应看到进度；取消后不留下不完整的文件。")),
  t(106,"product","in_progress","陈知",fa("改进首次登录的空状态","打开新项目后没有工单，页面需要告诉用户从哪里开始。","P2","2026-12-17","新项目和没有筛选结果时分别显示对应的空状态。")),
  t(105,"product","todo","",fa("把反馈入口移到帮助菜单","帮助菜单集中承载文档、反馈和版本信息，避免多个入口重复。","P3","不限","从帮助菜单可直接打开反馈，原有反馈内容保持一致。")),
  t(103,"product","in_progress","周白",fa("补上库存变更的操作记录","手动校准库存后，查看者应能追溯是谁在什么时候做了调整。","P1","2026-12-16","入库、出库及校准都在历史记录中有独立条目。")),
  t(101,"product","done","王予",fa("让确认卡片支持重新打开草稿","收起或刷新后，用户仍能从原卡片返回未确认草稿。","P2","2026-12-14","未确认草稿可重新编辑；已发布工单直接打开详情。")),
  t(99,"product","todo","陈知",fa("统一移动端空白页的操作按钮","核对三个页面的默认操作按钮文案与布局。","P3","不限","三个页面的主要操作按钮行为一致。")),
  t(98,"product","done","周白",fa("补齐导入失败的错误说明","将错误提示改成可执行的下一步，不暴露原始日志。","P2","不限","对文件损坏、格式错误和无权限三类原因分别提示。")),
  t(107,"ops","in_progress","林遥",fa("整理测试租户的接入清单","确认 Bot、网页身份、回调及成员权限的配置项。","P1","2026-12-19","新成员按清单可以完成一次非生产环境的建单联调。")),
  t(104,"ops","todo","",fa("准备数据库备份与恢复演练","整理定期备份、恢复验证和切换策略。","P2","不限","从一次测试备份恢复后，工单与审计记录可查询。")),
];
export const demoSession:Session = {actor:"林遥",csrf:"",defaultProject:"product",projects:[{id:"product",name:"产品协作"},{id:"ops",name:"交付与运维"}]};
export const demoHistory:History[] = [
  {kind:"create",actor:"林遥",at:"2026-12-14T07:24:00+08:00",text:"工单已创建。来源：网页手动提交。"},
  {kind:"append",actor:"陈知",at:"2026-12-14T09:18:00+08:00",text:"补充：在较慢的设备上导出更容易复现，建议用两种尺寸对照。"},
];
export const missingOf = (f:Fields) => [
  !f.title.trim() && "标题",!f.description.trim() && "需求说明",!(priorities as readonly string[]).includes(f.priority) && "优先级",
  !(f.due === "不限" || /^\d{4}-\d{2}-\d{2}$/.test(f.due)) && "截止日期",!f.acceptance.trim() && "验收标准",
].filter((x):x is string=>typeof x==="string");
export function day(s:string) {
  if (!s) return "—";
  if (s === "不限") return s;
  const match = /^\d{4}-(\d{2})-(\d{2})/.exec(s);
  return match ? `${Number(match[1])}月${Number(match[2])}日` : s;
}
export function queryMatches(ticket:Ticket,keyword:string) {
  return [ticket.id,ticket.fields.title,ticket.fields.description,ticket.assignee,ticket.fields.priority].some(v => String(v).toLowerCase().includes(keyword.trim().toLowerCase()));
}
