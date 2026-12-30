export const kinds={notice:'一般公告',maintenance:'維護通知',emergency:'緊急故障',release:'更新日誌'}
export const scopes={all:'全站',plan:'指定方案',node:'指定節點',user:'指定使用者'}
export interface Notice{
 id:string; revision:number; title:string;body:string;kind:keyof typeof kinds;scope:keyof typeof scopes
 targets:string[];start:number;end:number;dismissible:boolean
}
export interface Feed{announcements:Notice[];now:number}
