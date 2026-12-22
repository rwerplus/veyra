// CI-only: copy license notices for the exact npm dependency lock without
// executing any dependency code. Never include node_modules in the package.
import { readFile, mkdir, readdir, copyFile, writeFile, stat } from "node:fs/promises";
import path from "node:path";
const destination=process.argv[2];
if(!destination)throw new Error("destination required");
const root=path.resolve("frontend");
const lock=JSON.parse(await readFile(path.join(root,"package-lock.json"),"utf8"));
if(lock.lockfileVersion<3||!lock.packages)throw new Error("missing npm v3 lock");
const index=[];
for (const [relative,metadata] of Object.entries(lock.packages)) {
 if (!relative.startsWith("node_modules/") || metadata.dev || metadata.link) continue;
 const folder=path.resolve(root,relative);
 if(!folder.startsWith(root+path.sep))throw new Error("unexpected dependency path");
 let manifest;
 try { manifest=JSON.parse(await readFile(path.join(folder,"package.json"),"utf8")); } catch(error) {if(metadata.optional)continue;throw error}
 const output=path.join(destination,relative.replaceAll(/[/:\\]/g,"__")+"@"+manifest.version.replaceAll(/[^a-z0-9.-]/gi,"_"));
 await mkdir(output,{recursive:true});
 const files=[];
 for(const name of await readdir(folder)) {
   if(!/^(licen[sc]e|copying|notice)([-_.].*)?$/i.test(name))continue;
   const from=path.join(folder,name);
   if((await stat(from)).isFile()){await copyFile(from,path.join(output,name));files.push(name);}
 }
 index.push({name:manifest.name,version:manifest.version,license:manifest.license??metadata.license??"not declared",files});
}
await mkdir(destination,{recursive:true});
await writeFile(path.join(destination,"dependencies.json"),JSON.stringify(index,null,2)+"\n");
