import { useEffect, useMemo, useRef, useState } from "react";
import type { FormEvent, ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { ArrowDownRight, ArrowLeft, ArrowRight, ArrowUpRight, CalendarDays, Check, ChevronDown, Circle, CircleDot, ClipboardList, Columns3, History as AuditIcon, LayoutPanelLeft, ListFilter, Plus, Search, SquareStack, X } from "lucide-react";
import { api, HttpError } from "./api";
import { day,demoHistory,demoSession,missingOf,priorities,queryMatches,sample,statuses,statusName,vacant } from "./data";
import type { Detail,DraftInfo,Fields,History,Project,Session,Status,Ticket } from "./data";
import "./styles.css";

type View = "records"|"board"|"desk";
type Route = {kind:"list"}|{kind:"new"}|{kind:"ticket";id:number}|{kind:"draft";id:string};
const viewNames:Record<View,string>={records:"台账",board:"流转",desk:"值班台"};
const layouts = [{id:"records",icon:ClipboardList},{id:"board",icon:Columns3},{id:"desk",icon:LayoutPanelLeft}] as const;
const p0 = new URLSearchParams(location.search);
const isDemo = p0.get("demo")==="1";
function readRoute():Route {
  const s = location.hash.replace(/^#\/?/,"");
  if (s==="new") return {kind:"new"};
  if (/^ticket\/[1-9]\d*$/.test(s)) return {kind:"ticket",id:Number(s.slice(7))};
  if (/^draft\/[\w-]+$/.test(s)) return {kind:"draft",id:s.slice(6)};
  return {kind:"list"};
}
function getView():View {const q=p0.get("view");return q==="board"||q==="desk"?q:"records";}
const move=(route:string)=>{location.hash=route;};
const errorMessage=(err:unknown)=>err instanceof Error?err.message:"操作没有完成。";
function StatusChip({status}:{status:Status}) {return <span className={`state state-${status}`}>{status==="done"?<Check size={13}/>:status==="in_progress"?<CircleDot size={13}/>:<Circle size={12}/>} {statusName[status]}</span>;}
function Priority({priority}:{priority:string}){return <span className={`priority priority-${priority}`}><i aria-hidden/> {priority||"—"}</span>;}
function ID({id}:{id:number}){return <span className="ref">#{id}</span>;}
function Person({name}:{name?:string}){return name?<span className="person"><b aria-hidden>{Array.from(name)[0]?.toUpperCase()}</b><span>{name}</span></span>:<span className="muted">未指派</span>;}
function Empty({children}:{children:ReactNode}){return <div className="empty"><SquareStack size={26}/><p>{children}</p></div>;}

function Records({items,onSelect}:{items:Ticket[];onSelect:(t:Ticket)=>void}){
  const [sort,setSort]=useState<"latest"|"priority"|"due">("latest");
  const sorted=[...items].sort((a,b)=>sort==="priority"?a.fields.priority.localeCompare(b.fields.priority)||b.id-a.id:sort==="due"?(a.fields.due==="不限"?"9999":a.fields.due).localeCompare(b.fields.due==="不限"?"9999":b.fields.due)||b.id-a.id:b.id-a.id);
  return <section className="records-panel" aria-labelledby="records-title">
    <div className="section-bar"><div><h2 id="records-title">工单登记册</h2><p>{items.length} 条结果 · 点击标题查看细节</p></div><label className="inline">排序 <select value={sort} onChange={e=>setSort(e.target.value as typeof sort)}><option value="latest">最新优先</option><option value="priority">优先级</option><option value="due">截止日期</option></select></label></div>
    {sorted.length?<div className="table-scroll"><table><thead><tr><th scope="col">编号与主题</th><th scope="col">进度</th><th scope="col">优先级</th><th scope="col">负责人</th><th scope="col">截止</th><th scope="col"><span className="sr-only">打开</span></th></tr></thead><tbody>
    {sorted.map(t=><tr key={t.id}><td><button className="row-link" onClick={()=>onSelect(t)}><ID id={t.id}/><strong>{t.fields.title}</strong></button></td><td><StatusChip status={t.status}/></td><td><Priority priority={t.fields.priority}/></td><td><Person name={t.assignee}/></td><td className="due">{day(t.fields.due)}</td><td><ArrowUpRight className="row-arrow" size={15} aria-hidden/></td></tr>)}
    </tbody></table></div>:<Empty>当前筛选下没有工单。</Empty>}
    <div className="table-end"><span>WORKBENCH / REGISTER</span><span>共 {items.length} 条</span></div>
  </section>;
}
function Board({items,onSelect}:{items:Ticket[];onSelect:(t:Ticket)=>void}){
  const lanes:Record<Status,{label:string;caption:string}>={todo:{label:"01",caption:"已接受，尚未开始"},in_progress:{label:"02",caption:"有人在跟进"},done:{label:"03",caption:"已完成的记录"}};
  return <section className="lanes" aria-label="工单流转看板">{statuses.map(status=>{
    const tasks=items.filter(t=>t.status===status);
    return <section className={`lane lane-${status}`} key={status} aria-labelledby={`lane-${status}`}>
      <header className="lane-head"><div><span className="lane-no">{lanes[status].label} / STAGE</span><h2 id={`lane-${status}`}>{statusName[status]}</h2><small>{lanes[status].caption}</small></div><span className="lane-count">{tasks.length}</span></header>
      <div className="lane-items">{tasks.map(t=><article key={t.id} className="card"><div className="between"><ID id={t.id}/><Priority priority={t.fields.priority}/></div><button className="card-link" onClick={()=>onSelect(t)}>{t.fields.title}<ArrowUpRight size={14}/></button><p>{t.fields.description}</p><footer><Person name={t.assignee}/><span className="date-tag"><CalendarDays size={13}/> {day(t.fields.due)}</span></footer></article>)}{!tasks.length&&<Empty>这列暂无工单</Empty>}</div>
    </section>;
  })}</section>;
}
function Desk({items,detail,selected,onSelect,loading,actor,onUpdate}:{items:Ticket[];detail:Detail|null;selected:number|null;onSelect:(t:Ticket)=>void;loading:boolean;actor:string;onUpdate:(id:number,body:Partial<Pick<Ticket,"assignee"|"status">>&{priority?:string})=>Promise<void>}){
  const [tab,setTab] = useState<"all"|"active">("all");
  const list=tab==="active"?items.filter(t=>t.status!=="done"):items;
  return <section className="desk-panel" aria-label="值班台工作区">
    <aside className="queue"><div className="queue-header"><span className="eyebrow">QUEUE / 待阅</span><h2>处理队列</h2><div className="queue-tabs"><button type="button" aria-pressed={tab==="all"} onClick={()=>setTab("all")}>全部</button><button type="button" aria-pressed={tab==="active"} onClick={()=>setTab("active")}>未结</button></div></div>
    {list.map(t=><button className="queue-item" key={t.id} aria-current={selected===t.id} onClick={()=>onSelect(t)}><span className="between"><ID id={t.id}/><Priority priority={t.fields.priority}/></span><strong>{t.fields.title}</strong><span className="between"><small>{statusName[t.status]}</small><small>{day(t.fields.due)}</small></span></button>)}
    {!list.length&&<Empty>暂无工单</Empty>}</aside>
    <div className="desk-reading">{detail?<DetailPane detail={detail} actor={actor} onUpdate={onUpdate} inline/>: <Empty>{loading?"正在加载详情…":"选择左侧工单，查看说明与处理记录。"}</Empty>}</div>
  </section>;
}
const changeName:Record<string,string>={create:"创建工单",append:"追加说明",status:"状态更新",priority:"优先级变更",assignee:"调整指派"};
function recordText(s:string){try{const r=JSON.parse(s) as {before?:string;after?:string};if(r.before!==undefined&&r.after!==undefined)return `${r.before||"未设置"} → ${r.after||"未设置"}`;}catch {return s;}return s;}
function DetailPane({detail,actor,onUpdate,inline=false}:{detail:Detail;actor:string;onUpdate:(id:number,body:{status?:Status;priority?:string;assignee?:string})=>Promise<void>;inline?:boolean}){
  const {ticket:t,records,role}=detail;
  const canChange=role==="lead"||actor===t.assignee;
  const [busy,setBusy]=useState(false);const [error,setError]=useState("");
  const [editMode,setEditMode]=useState(false);
  useEffect(()=>{setEditMode(false);setError("");},[t.id]);
  async function submit(e:FormEvent<HTMLFormElement>){
    e.preventDefault();setBusy(true);setError("");
    const f=new FormData(e.currentTarget);
    const nextStatus=String(f.get("status")||"") as Status;
    const nextPriority=String(f.get("priority")||"");const nextAssignee=String(f.get("assignee")||"");
    try {await onUpdate(t.id,{...(nextStatus&&nextStatus!==t.status?{status:nextStatus}:{}),...(role==="lead"&&nextPriority&&nextPriority!==t.fields.priority?{priority:nextPriority}:{}),...(role==="lead"&&nextAssignee!==t.assignee?{assignee:nextAssignee}:{})});setEditMode(false);}
    catch(err){setError(errorMessage(err));}finally{setBusy(false);}
  }
  return <article className={`detail-pane ${inline?"inline-detail":""}`}>
    <header className="detail-head"><div className="between"><span className="eyebrow">工单详情 <ID id={t.id}/></span><StatusChip status={t.status}/></div><h2>{t.fields.title}</h2><div className="facts"><Priority priority={t.fields.priority}/><Person name={t.assignee}/><span className="date-tag"><CalendarDays size={15}/> {day(t.fields.due)}</span></div></header>
    <div className="detail-body">
      <section><h3>需求说明</h3><p className="long-copy">{t.fields.description}</p></section>
      <section className="acceptance"><h3><Check size={17}/> 验收标准</h3><p className="long-copy">{t.fields.acceptance}</p></section>
      {canChange&&(!editMode?<button className="secondary" onClick={()=>setEditMode(true)}>更新工单</button>:<form onSubmit={submit} className="update-form">
        <label>状态<select aria-label="状态" name="status" defaultValue={t.status}>{statuses.map(s=><option key={s} value={s}>{statusName[s]}</option>)}</select></label>
        {role==="lead"&&<><label>优先级<select aria-label="优先级" name="priority" defaultValue={t.fields.priority}>{priorities.map(p=><option key={p}>{p}</option>)}</select></label><label>指派给<input name="assignee" defaultValue={t.assignee} placeholder="飞书 Open ID，留空取消" /></label></>}
        {error&&<p role="alert">{error}</p>}
        <div className="form-actions"><button className="primary" disabled={busy}>保存变更</button><button type="button" className="secondary" onClick={()=>setEditMode(false)}>取消</button></div>
      </form>)}
      <section className="history"><h3><AuditIcon size={16}/> 工单轨迹</h3>
        {records.length?<ol>{records.map((r,i)=><li key={i}><i aria-hidden/><div><strong>{changeName[r.kind]||r.kind}</strong><small>{r.actor} · {day(r.at)}</small><p className="long-copy">{recordText(r.text)}</p></div></li>)}</ol>:<p className="muted">暂无操作记录。</p>}
      </section>
    </div>
  </article>;
}

function DraftForm({d,projects,project,onSave,onConfirm,isNew,busy}:{d:DraftInfo|null;projects:Project[];project:string;onSave:(project:string,fields:Fields)=>Promise<void>;onConfirm:(appendTo?:number)=>Promise<void>;isNew:boolean;busy:boolean}){
  const [dirty,setDirty]=useState(false);const [error,setError]=useState("");const [openEditor,setOpenEditor]=useState(false);
  const val=d?.draft.fields||vacant;const revision=d?.draft.revision;
  useEffect(()=>{setDirty(false);setOpenEditor(false);setError("");},[d?.draft.id,revision]);
  const missing=d?.missing||[];
  async function submit(e:FormEvent<HTMLFormElement>){e.preventDefault();setError("");const f=new FormData(e.currentTarget);const next:Fields={title:String(f.get("title")||""),description:String(f.get("description")||""),priority:String(f.get("priority")||""),due:f.get("noDue")==="on"?"不限":String(f.get("due")||""),acceptance:String(f.get("acceptance")||"")};
    try {await onSave(String(f.get("project")||project),next);setOpenEditor(false);setDirty(false);}catch(err){setError(errorMessage(err));}
  }
  async function confirm(appendTo?:number){setError("");try{await onConfirm(appendTo);}catch(err){setError(errorMessage(err));}}
  const editor=isNew||openEditor||missing.length>0;
  return <article className="draft-panel"><header className="draft-head"><span className="eyebrow">{isNew?"STEP 01 / 起草":"STEP 02 / 核对"}</span><h2>{isNew?"新建工单草稿":"确认工单"}</h2><p>只有确认后才会写入工单。草稿可以先留空稍后补全。</p></header>
    <div className="draft-content">
      {error&&<p className="error" role="alert">{error}</p>}
      {!isNew&&missing.length>0&&<p className="notice" role="status">尚待补充：{missing.join("、")}</p>}
      {editor?<form onChange={()=>setDirty(true)} onSubmit={submit} key={`${d?.draft.id||"new"}-${revision||0}`}>
        {isNew&&<label>所属项目<select name="project" defaultValue={project} required>{projects.map(p=><option value={p.id} key={p.id}>{p.name}</option>)}</select></label>}
        <label>工单标题<input name="title" defaultValue={val.title} placeholder="例如：修复导出失去响应" maxLength={160}/></label>
        <label>需求说明<textarea rows={4} name="description" defaultValue={val.description} maxLength={6000} placeholder="遇到了什么？希望发生什么？"/></label>
        <div className="form-grid"><label>优先级<select aria-label="优先级" name="priority" defaultValue={val.priority}><option value="">待定</option>{priorities.map(p=><option key={p}>{p}</option>)}</select></label><div><label>截止日期<input name="due" type="date" defaultValue={val.due==="不限"?"":val.due} /></label><label className="check"><input name="noDue" type="checkbox" defaultChecked={val.due==="不限"}/> 明确不限</label></div></div>
        <label>验收标准<textarea rows={3} name="acceptance" defaultValue={val.acceptance} maxLength={4000} placeholder="怎样确认任务真的完成了？"/></label>
        <div className="form-actions"><button className="primary" disabled={busy}>{busy?"保存中…":isNew?"保存并预览":"保存草稿"}</button>{!isNew&&!missing.length&&<button type="button" className="secondary" onClick={()=>{setOpenEditor(false);setDirty(false);}}>取消编辑</button>}</div>
      </form>:<div>
        <h3>{val.title}</h3><div className="facts"><Priority priority={val.priority}/><span className="date-tag"><CalendarDays size={15}/> {day(val.due)}</span></div><p className="long-copy">{val.description}</p><h4>验收标准</h4><p className="long-copy">{val.acceptance}</p><button className="secondary" onClick={()=>setOpenEditor(true)}>编辑草稿</button>
      </div>}
      {!editor&&d&&!missing.length&&<div className="confirm-block">
        {d.matches?.length>0&&<><h3>同项目的相似工单</h3><p>可以追加说明，也可另建新单。</p>{d.matches.map(m=><div className="match" key={m.id}><div><ID id={m.id}/> {m.fields.title}</div><button className="secondary" disabled={busy||dirty} onClick={()=>void confirm(m.id)}>确认追加</button></div>)}</>}
        <button className="primary" disabled={busy||dirty} onClick={()=>void confirm()}>{busy?"确认中…":"确认新建工单"}</button>
      </div>}
    </div>
  </article>;
}

function App() {
  const [view,setView] = useState<View>(getView);const [route,setRoute]=useState<Route>(readRoute);
  const [session,setSession]=useState<Session|null>(isDemo?demoSession:null);
  const [loadingSession,setLoadingSession]=useState(!isDemo);
  const [project,setProject]=useState(isDemo?demoSession.defaultProject:"");
  const [demo,setDemo]=useState(sample);const [localHistory,setLocalHistory]=useState<Record<number,History[]>>({});const [samples,setSamples]=useState<Record<string,DraftInfo>>({});
  const [tickets,setTickets]=useState<Ticket[]>([]);const [details,setDetails]=useState<Detail|null>(null);
  const [draft,setDraft]=useState<DraftInfo|null>(null);const [listBusy,setListBusy]=useState(false);const [detailBusy,setDetailBusy]=useState(false);
  const [error,setError]=useState("");const [listError,setListError]=useState("");const [routeError,setRouteError]=useState("");const [busy,setBusy]=useState(false);
  const [keyword,setKeyword]=useState("");const [filter,setFilter]=useState<"all"|Status>("all");
  const heading=useRef<HTMLHeadingElement>(null);
  useEffect(()=>{const fn=()=>setRoute(readRoute());window.addEventListener("hashchange",fn);return ()=>window.removeEventListener("hashchange",fn);},[]);
  useEffect(()=>{if(isDemo)return;api.session().then(s=>{setSession(s);setProject(s.defaultProject||s.projects[0]?.id||"");}).catch(e=>{if(!(e instanceof HttpError&&e.status===401))setError(errorMessage(e));}).finally(()=>setLoadingSession(false));},[]);
  useEffect(()=>{
    if(isDemo){setTickets(demo.filter(t=>t.project===project));return;}
    if(!session||!project){setTickets([]);return;}let stale=false;setTickets([]);setListBusy(true);setListError("");
    api.tickets(project).then(d=>{if(!stale)setTickets(d.tickets||[]);}).catch(err=>{if(!stale)setListError(errorMessage(err));}).finally(()=>{if(!stale)setListBusy(false);});
    return ()=>{stale=true;};
  },[session,project,demo]);
  const filtered=useMemo(()=>tickets.filter(t=>(filter==="all"||filter===t.status)&&queryMatches(t,keyword)),[filter,keyword,tickets]);
  const shownTicket=route.kind==="ticket"?route.id:view==="desk"&&route.kind==="list"?filtered[0]?.id:null;
  useEffect(()=>{
    setDetails(null);setRouteError("");if(!shownTicket)return;
    if(isDemo){const t=demo.find(x=>x.id===shownTicket);if(t)setDetails({ticket:t,records:localHistory[t.id]||demoHistory,role:"lead"});else setRouteError("找不到示例工单。");return;}
    if(!session)return;let stale=false;setDetailBusy(true);
    api.ticket(shownTicket).then(x=>{if(!stale)setDetails({...x,records:x.records||[]});}).catch(e=>{if(!stale)setRouteError(errorMessage(e));}).finally(()=>{if(!stale)setDetailBusy(false);});
    return ()=>{stale=true;};
  },[shownTicket,session,demo,localHistory]);
  useEffect(()=>{
    setDraft(null);if(route.kind!=="draft")return;setRouteError("");
    if(isDemo){setDraft(samples[route.id]||null);if(!samples[route.id])setRouteError("这个示例草稿已失效，请重新建单。");return;}
    if(!session)return;let stale=false;
    api.draft(route.id).then(x=>{if(stale)return;if(x.draft.ticketId){move("ticket/"+x.draft.ticketId);return;}setDraft({...x,missing:x.missing||[],matches:x.matches||[]});}).catch(e=>{if(!stale)setRouteError(errorMessage(e));});
    return ()=>{stale=true;};
  },[route,samples,session]);
  useEffect(()=>{if(route.kind!=="list"&&!(view==="desk"&&route.kind==="ticket"))heading.current?.focus();},[route.kind,view]);
  function choose(v:View){setView(v);const url=new URL(location.href);url.searchParams.set("view",v);history.replaceState(null,"",url);}
  function select(t:Ticket){move("ticket/"+t.id);}
  function chooseProject(id:string){setFilter("all");setKeyword("");setProject(id);move("");}
  function exampleLink(){const u=new URL(location.href);u.searchParams.set("demo","1");u.hash="";return u.toString();}
  function leaveDemo(){const u=new URL(location.href);u.searchParams.delete("demo");u.hash="";return u.toString();}
  const activeProject=session?.projects.find(x=>x.id===project);
  const listRoute=route.kind==="list"||view==="desk"&&route.kind==="ticket";
  const total=tickets.length;
  const stats=statuses.map(s=>[s,tickets.filter(t=>t.status===s).length] as const);
  async function saveDraft(pid:string,fields:Fields){
    if(!session)return;setBusy(true);
    try {
      if(isDemo){
        const id=route.kind==="draft"?route.id:crypto.randomUUID();
        const o=samples[id];const matches=demo.filter(t=>t.project===pid&&t.status!=="done"&&t.fields.title===fields.title);
        setSamples(s=>({...s,[id]:{draft:{id,project:pid,revision:(o?.draft.revision||0)+1,fields},missing:missingOf(fields),matches}}));
        if(route.kind!=="draft")move("draft/"+id);
      }else if(route.kind==="draft"){
        const next=await api.edit(session.csrf,route.id,fields);setDraft({...next,matches:next.matches||[],missing:next.missing||[]});
      }else{const {draft:d}=await api.newDraft(session.csrf,pid,fields);move("draft/"+d.id);}
    }finally{setBusy(false);}
  }
  async function confirmDraft(appendTo?:number){
    if(!session||!draft)return;setBusy(true);
    try {
      if(isDemo){const id=appendTo||Math.max(...demo.map(x=>x.id),108)+1;const pid=draft.draft.project||project;
        if(!appendTo)setDemo(ts=>[{id,project:pid,owner:session.actor,assignee:"",status:"todo",fields:draft.draft.fields,created:new Date().toISOString()},...ts]);
        const item:History={kind:appendTo?"append":"create",actor:session.actor,at:new Date().toISOString(),text:appendTo?draft.draft.fields.description:"从网页示例创建工单。"};
        setLocalHistory(prev=>({...prev,[id]:[...(prev[id]||(appendTo?demoHistory:[])),item]}));
        move("ticket/"+id);
      }else{
        const next=await api.confirm(session.csrf,draft.draft,appendTo);const pid=draft.draft.project||project;move("ticket/"+next.ticketId);if(pid!==project){setProject(pid);}else{void api.tickets(pid).then(fresh=>setTickets(fresh.tickets||[])).catch(e=>setListError(errorMessage(e)));}
      }
    }finally{setBusy(false);}
  }
  async function update(id:number,body:{status?:Status;priority?:string;assignee?:string}){
    if(!session||!Object.keys(body).length)return;
    if(isDemo){
      setDemo(ts=>ts.map(t=>t.id===id?{...t,status:body.status||t.status,assignee:body.assignee??t.assignee,fields:{...t.fields,priority:body.priority||t.fields.priority}}:t));
      const at=new Date().toISOString();
      setLocalHistory(prev=>({...prev,[id]:[...(prev[id]||demoHistory),...Object.entries(body).map(([key,value])=>({kind:key,actor:session.actor,at,text:String(value||"未设置")}))]}));return;
    }
    await api.update(session.csrf,id,body);
    const res = await api.ticket(id);setDetails({...res,records:res.records||[]});const fresh=await api.tickets(project);setTickets(fresh.tickets||[]);
  }
  return <div className={`app view-${view}`}>
    <a className="skip" href="#content" onClick={e=>{e.preventDefault();document.getElementById("content")?.focus();}}>跳转到内容</a>
    <header className="top"><a className="brand" href="#/" aria-label="团队工作台首页"><span className="mark"><LayersLogo/></span><span>团队工作台<small>TEAM WORKBENCH</small></span></a>
      <nav className="switch" aria-label="工作台版式">{layouts.map(({id,icon:Icon})=><button key={id} type="button" aria-pressed={view===id} onClick={()=>choose(id)}><Icon size={16}/>{viewNames[id]}</button>)}</nav>
      <div className="top-right">{isDemo?<a className="exit-demo" href={leaveDemo()}>退出示例 <ArrowUpRight size={14}/></a>:session?<form className="signout" action="/logout" method="post"><input type="hidden" name="csrf" value={session.csrf}/><button type="submit" className="quiet">退出登录</button></form>:<a className="quiet" href="/login">飞书登录 <ArrowUpRight size={14}/></a>}</div>
    </header>
    <main id="content" tabIndex={-1} className="shell">
      {isDemo&&<div className="demo-note"><i aria-hidden/> <strong>演示工作区</strong><span>示例数据只保存在当前页面，不会写入服务器。</span></div>}
      {loadingSession?<Empty>正在连接工作台…</Empty>:!session?<section className="login"><span className="eyebrow">WORKBENCH / 登录</span><h1>从需求到交付，<br/>都有记录。</h1><p>用飞书登录后查看你的项目、工单与审计记录。也可以先体验不联网的示例工作区。</p>{error&&<p className="error" role="alert">{error}</p>}<div className="form-actions"><a className="primary" href="/login">用飞书登录 <ArrowRight size={16}/></a><a className="secondary" href={exampleLink()}>打开示例</a></div></section>:<>
        {listRoute?<><div className="hero"><div className="hero-copy"><span className="eyebrow">01 / 项目协作</span><h1>{activeProject?.name||"工单工作台"}</h1><p>{view==="records"?"清楚记录每一件待办。":view==="board"?"让需求沿着进度向前走。":"从队列到细节，把今天的事一件件理清。"}</p></div>
            <div className="hero-right"><label className="project-select"><span>当前项目</span><div><select aria-label="当前项目" value={project} onChange={e=>chooseProject(e.target.value)}>{session.projects.map(p=><option value={p.id} key={p.id}>{p.name}</option>)}</select><ChevronDown size={15}/></div></label><button className="primary" disabled={!project} onClick={()=>move("new")}><Plus size={18}/> 新建工单</button></div>
          </div>
          <section className="stat-row" aria-label="项目进度"><div className="stat-total"><span>项目工单</span><strong>{total}</strong><ArrowDownRight size={20}/></div>{stats.map(([st,count])=><button type="button" key={st} aria-pressed={filter===st} className={`stat stat-${st}`} onClick={()=>{setFilter(filter===st?"all":st);if(view==="desk"&&route.kind==="ticket")move("");}}><span>{statusName[st]}</span><strong>{count}</strong></button>)}</section>
          <div className="toolbar"><label className="search"><Search size={17}/><input aria-label="搜索工单" placeholder="搜索编号、工单或负责人" value={keyword} onChange={e=>{setKeyword(e.target.value);if(view==="desk"&&route.kind==="ticket")move("");}}/>{keyword&&<button type="button" className="icon-button" aria-label="清空搜索" onClick={()=>setKeyword("")}><X size={14}/></button>}</label><label className="status-filter"><ListFilter size={16}/><select aria-label="筛选状态" value={filter} onChange={e=>{setFilter(e.target.value as "all"|Status);if(view==="desk"&&route.kind==="ticket")move("");}}><option value="all">全部状态</option>{statuses.map(s=><option key={s} value={s}>{statusName[s]}</option>)}</select></label><span className="view-caption"><i/> {viewNames[view]}视图</span></div>
          {listError&&<p role="alert" className="error">{listError}</p>}{routeError&&<p role="alert" className="error">{routeError}</p>}
          {!project?<Empty>还没有可访问项目，请联系项目负责人。</Empty>:listBusy?<Empty>正在读取工单…</Empty>:view==="records"?<Records items={filtered} onSelect={select}/>:view==="board"?<Board items={filtered} onSelect={select}/>:<Desk items={filtered} detail={details} loading={detailBusy} selected={shownTicket||null} onSelect={select} actor={session.actor} onUpdate={update}/>}
        </>:<>
          <div className="subnav"><button className="quiet" onClick={()=>move("")}><ArrowLeft size={16}/> 返回工单</button><h1 tabIndex={-1} ref={heading} className="sr-only">{route.kind==="ticket"?"工单详情":route.kind==="draft"?"确认工单":"新建工单草稿"}</h1></div>
          {routeError?<p role="alert" className="error">{routeError}</p>:route.kind==="ticket"?(details?<DetailPane detail={details} actor={session.actor} onUpdate={update}/>:<Empty>正在读取工单详情…</Empty>):route.kind==="draft"&&!draft?<Empty>正在读取草稿…</Empty>:<DraftForm d={route.kind==="draft"?draft:null} project={(draft?.draft?.project)||project} projects={session.projects} isNew={route.kind==="new"} busy={busy} onSave={saveDraft} onConfirm={confirmDraft}/>}
        </>}
      </>}
      <footer className="page-footer"><span>团队工作台</span><span>WORKBENCH / 工单与轨迹</span></footer>
    </main>
  </div>;
}
function LayersLogo(){return <svg aria-hidden="true" viewBox="0 0 36 36" fill="none"><path d="M7 11h21l-6 5H7v-5Zm0 8h16l-6 5H7v-5Zm0 8h10l-4 4H7v-4Z" fill="currentColor"/></svg>;}
createRoot(document.getElementById("root")!).render(<App/>);
