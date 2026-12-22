import { createContext,useContext,useState,type ReactNode } from "react"
import { AlertDialog,AlertDialogAction,AlertDialogCancel,AlertDialogContent,AlertDialogDescription,AlertDialogFooter,AlertDialogHeader,AlertDialogTitle } from "@/components/ui/alert-dialog"

const ConfirmContext=createContext<(message:string)=>Promise<boolean>>(async()=>false)
export function useConfirm(){return useContext(ConfirmContext)}
export function ConfirmProvider({children}:{children:ReactNode}){
 const [request,setRequest]=useState<{message:string;resolve:(value:boolean)=>void}|null>(null)
 const finish=(value:boolean)=>{if(request){request.resolve(value);setRequest(null)}}
 return <ConfirmContext.Provider value={message=>new Promise(resolve=>setRequest({message,resolve}))}>{children}
 <AlertDialog open={request!==null} onOpenChange={open=>{if(!open)finish(false)}}><AlertDialogContent>
 <AlertDialogHeader><AlertDialogTitle>确认操作</AlertDialogTitle><AlertDialogDescription>{request?.message}</AlertDialogDescription></AlertDialogHeader>
 <AlertDialogFooter><AlertDialogCancel onClick={()=>finish(false)}>取消</AlertDialogCancel><AlertDialogAction onClick={()=>finish(true)}>确认</AlertDialogAction></AlertDialogFooter>
 </AlertDialogContent></AlertDialog></ConfirmContext.Provider>
}
