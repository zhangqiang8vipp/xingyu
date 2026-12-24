import React,{useEffect,useRef,useState} from "react";
import "./native.css"
import { createRoot } from "react-dom/client";
import Studio from "../../site/packages/studio/Studio";
import type { Host } from "../../site/packages/studio/client";

type Native = {
  core: {
    invoke<T>(command: string, args?: Record<string, unknown>): Promise<T>;
  };
  event: { listen(name: string, handler: () => void): Promise<() => void> };
};
const native = (window as Window & { __TAURI__?: Native }).__TAURI__;
function invoke<T>(cmd: string, args?: Record<string, unknown>) {
  if (!native) return Promise.reject<T>(new Error("请在星屿桌面端打开工作台"));
  return native.core.invoke<T>(cmd, args);
}
type Runtime=Window&{
 XYApp:{hydrateAll():Promise<void>;switchView(view:string):void;setTheme(theme:string):void;activeConvId:string;conversations:{id:string}[];refreshNative():Promise<void>};
 XYChat:{selectConversation(id:string):Promise<void>;handleSSE(event:unknown):void;toggleInspector(force:boolean):void;state:{inspectorTab:string}};
 XYPrefs:{openPrefs(tab:string):Promise<void>;openSpotlight():void}
}
function NativePanel({tool,id,dark}:{tool:string;id:string;dark:boolean}){
 const container=useRef<HTMLDivElement>(null)
 const [error,fail]=useState("")
 useEffect(()=>{
 const node=document.getElementById("native-tools")
 if(!node||!container.current||!native){fail("请在桌面应用中打开本机功能");return}
 const runtime=window as unknown as Runtime
 const app=runtime.XYApp
 let alive=true
 container.current.appendChild(node)
 node.hidden=false
 app.setTheme(dark?"dark":"light")
 async function open(){
 const chat=tool==="chat"||tool==="sessions"||tool==="invite"
 const prefs=tool.startsWith("prefs-")
 const target=chat?"chat":prefs||tool==="spotlight"?"projects":tool
 await app.hydrateAll()
 if(!alive)return
 app.switchView(target)
 if(chat){
 const active=app.conversations.find(c=>c.id===id)||app.conversations[0]
 if(active)await runtime.XYChat.selectConversation(active.id)
 if(!alive)return
 if(tool==="invite")document.getElementById("btnJoinByInvite")?.click()
 else if(active){runtime.XYChat.state.inspectorTab=tool==="sessions"?"sessions":"members";runtime.XYChat.toggleInspector(true)}
 }
 if(prefs)await runtime.XYPrefs.openPrefs(tool.slice(6))
 if(tool==="spotlight")runtime.XYPrefs.openSpotlight()
 }
 open().catch(e=>{if(alive)fail(String(e))})
 const poll=setInterval(()=>{if(!document.hidden)void app.refreshNative()},15000)
 return ()=>{alive=false;clearInterval(poll);node.hidden=true;document.body.appendChild(node)
 for(const name of ["prefBackdrop","sheetBackdrop","spotlightBackdrop","diffSheetBackdrop"]){const el=document.getElementById(name);if(el)el.hidden=true}}
 },[tool,id,dark])
 return <div ref={container} style={{height:"100%"}}>{error&&<p role="alert">{error}</p>}</div>
}
const desktop: Host = {
 tools:[["chat","高级会话与成员","Chat tools"],["sessions","关联 CLI 会话","CLI sessions"],["invite","邀请码加入","Join by code"],["directory","通讯录与组织","Directory"],["projects","本地项目与历史","Local projects"],["knowledge","知识编辑与版本","Knowledge"],["spotlight","全局搜索","Global search"],["prefs-general","连接与节点","Connection"],["prefs-cli","CLI 与模型","CLI & models"],["prefs-worktree","工作树","Worktrees"],["prefs-bootstrap","接入配置","Setup"],["prefs-security","安全与账号","Security"],["prefs-perf","性能与日志","Performance"]],
 renderTool:(tool,id,dark)=><NativePanel tool={tool} id={id} dark={dark}/>,
  request: (path, body, method) =>
    invoke("studio_api", {
      path,
      body: body ?? null,
      method: method ?? (body === undefined ? "GET" : "POST"),
    }),
  async subscribe(refresh) {
    if (!native) throw Error("Tauri unavailable");
    const stop = await native.event.listen("studio-sse", (event?:{payload:unknown})=>{
 refresh()
 const panel=document.getElementById("native-tools")
 if(panel&&!panel.hidden)(window as unknown as Runtime).XYChat.handleSSE(event?.payload)
 });
    try {
      await invoke("studio_sse_start");
    } catch (e) {
      stop();
      throw e;
    }
    return stop;
  },
  legacy() {
    location.assign("/index.html?classic=1");
  },
  async diff(room) {
    const state = await invoke<{
      projects: { room: string; path: string; exists: boolean }[];
    }>("get_state");
    const project = state.projects.find((p) => p.room === room && p.exists);
    if (!project)
      throw Error("当前工作室未绑定本机项目，请在原版工作台中配置。");
    return invoke("get_project_git_diff", { projectDir: project.path });
  },
};
createRoot(document.getElementById("root")!).render(<Studio host={desktop} />);
