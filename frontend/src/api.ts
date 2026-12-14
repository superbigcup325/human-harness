import type { Detail, Draft, DraftInfo, Fields, Session, Ticket } from "./data";
export class HttpError extends Error {
  constructor(public readonly status:number, message:string) {super(message);}
}
async function fetchJSON<T>(path:string, csrf?:string, method="GET", body?:unknown):Promise<T> {
  const response = await fetch("/api/v1"+path, {
    method, credentials:"same-origin",
    headers:{"Accept":"application/json",...(body!==undefined?{"Content-Type":"application/json"}:{}),...(csrf?{"X-CSRF-Token":csrf}:{})},
    ...(body!==undefined?{body:JSON.stringify(body)}:{}),
  });
  if (!response.ok) {
    const msg:Record<number,string> = {400:"请求不符合工单规则，请检查后重试。",401:"请先使用飞书登录。",403:"当前账号没有操作权限。",404:"找不到该记录，或没有访问权限。",409:"该草稿已更新，请刷新后再次确认。"};
    throw new HttpError(response.status,msg[response.status]||"暂时无法连接工作台，请稍后重试。");
  }
  if (response.status===204) return undefined as T;
  return response.json() as Promise<T>;
}
export const api = {
  session: () => fetchJSON<Session>("/session"),
  tickets: (project:string) => fetchJSON<{tickets:Ticket[]}>("/tickets?project="+encodeURIComponent(project)),
  ticket: (id:number) => fetchJSON<Detail>("/tickets/"+id),
  newDraft: (csrf:string,project:string,fields:Fields) => fetchJSON<{draft:Draft}>("/drafts",csrf,"POST",{project,fields}),
  draft: (id:string) => fetchJSON<DraftInfo>("/drafts/"+encodeURIComponent(id)),
  edit: (csrf:string,id:string,fields:Fields) => fetchJSON<{draft:Draft}>("/drafts/"+encodeURIComponent(id),csrf,"PUT",{fields}),
  confirm: (csrf:string,draft:Draft,appendTo?:number) => fetchJSON<{ticketId:number}>("/drafts/"+encodeURIComponent(draft.id)+"/confirm",csrf,"POST",{revision:draft.revision,...(appendTo?{appendTo}:{})}),
  update: (csrf:string,id:number,body:{status?:string;priority?:string;assignee?:string}) => fetchJSON<unknown>("/tickets/"+id+"/update",csrf,"POST",body),
};
