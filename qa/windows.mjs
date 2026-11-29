import assert from "node:assert/strict";
import {execFile,spawn} from "node:child_process";
import {mkdir,mkdtemp,readFile,rm,stat,writeFile} from "node:fs/promises";
import {tmpdir} from "node:os";
import {dirname,join,resolve} from "node:path";
import {fileURLToPath} from "node:url";
import {promisify} from "node:util";

const [argLauncher, arch, argOut] = process.argv.slice(2);
assert.equal(process.platform,"win32");
assert.ok(["x64","arm64"].includes(arch));
assert.equal(process.arch,arch);

const launcher = resolve(argLauncher);
const launcherPE = await readFile(launcher);
const offset = launcherPE.readUInt32LE(0x3c);
assert.equal(launcherPE.subarray(offset,offset+4).toString(),"PE\u0000\u0000");
assert.equal(launcherPE.readUInt16LE(offset+4),arch === "x64" ? 0x8664 : 0xaa64);
console.log("Running the candidate ZIP executable for native Windows " + arch + ".");

const system = join(process.env.SystemRoot,"System32");
const exec = promisify(execFile);
const wait = ms => new Promise(resolve => setTimeout(resolve, ms));
async function stop(child) {
  if (!child?.pid || child.exitCode !== null) return;
  try {
    await exec(join(system,"taskkill.exe"),["/PID",String(child.pid),"/T","/F"],
      {windowsHide:true,timeout:8000});
  } catch (error) {
    if (child.exitCode !== null) return;
    child.kill();
    throw new Error("Could not stop the isolated process tree", {cause:error});
  }
}
async function until(get,child,description) {
  const deadline = Date.now()+22_000;
  do {
    if (child.exitCode !== null || child.spawnFailure) throw new Error(description + " (process exited)");
    const value = await get().catch(() => undefined);
    if (value) return value;
    await wait(90);
  } while (Date.now() < deadline);
  throw new Error(description);
}
function launch(file,args,options) {
  const child = spawn(file,args,{windowsHide:true,...options});
  child.on("error",() => { child.spawnFailure = true; });
  return child;
}
const edgeRoots = [
  process.env["ProgramFiles(x86)"],process.env.ProgramFiles,process.env.ProgramW6432
].filter(Boolean);
let edge;
for (const root of new Set(edgeRoots)) {
  const candidate = join(root,"Microsoft","Edge","Application","msedge.exe");
  if ((await stat(candidate).catch(() => null))?.isFile()) {
    edge = candidate;
    break;
  }
}
assert.ok(edge,"Microsoft Edge is required for the native Windows UI test.");

const scratch = await mkdtemp(join(tmpdir(),"brief-062-"));
const profile = join(scratch,"studio");
const browserProfile = join(scratch,"edge");
const output = resolve(argOut);
await mkdir(output,{recursive:true});
const proxy = "http://127.0.0.1:1";
let app,browser,test;
try {
  app = launch(launcher,["--no-browser","--skip-updates","--data-dir",profile],{
    env:{...process.env,LOCALAPPDATA:scratch,HTTP_PROXY:proxy,HTTPS_PROXY:proxy,NO_PROXY:"127.0.0.1"},
    stdio:["ignore","pipe","ignore"],
  });
  let ready = "";
  app.stdout.on("data",data => {
    if (ready.length < 8192) ready += data.toString();
  });
  const bootstrap = await until(async () => ready.match(/(http:\/\/127\.0\.0\.1:\d+)\/#key=([\w-]{43})/),
    app,"The candidate did not publish a localhost URL");
  const [url,base,key] = bootstrap;
  let cookie;
  async function api(path,payload) {
    const headers = {Origin:base,"Content-Type":"application/json","X-BriefStudio-Request":"1"};
    if (cookie) headers.Cookie = cookie;
    const response = await fetch(base+path,{
      method:payload === undefined ? "GET" : "POST",
      headers,body:payload === undefined ? undefined : JSON.stringify(payload),
      signal:AbortSignal.timeout(6000),
    });
    assert.ok(response.ok,path + " returned HTTP " + response.status);
    if (path === "/api/bootstrap") {
      const setCookie = response.headers.getSetCookie();
      assert.ok(setCookie.length > 0,"The app must issue a session cookie");
      cookie = setCookie.map(entry => entry.split(";")[0]).join("; ");
    }
    const body = await response.text();
    return body ? JSON.parse(body) : null;
  }
  await api("/api/bootstrap",{key});
  const initial = await api("/api/state");
  assert.equal(initial.version.replace(/^v/,""),"0.6.2");
  assert.equal(initial.onboardingComplete,false);
  assert.equal((await api("/api/briefs")).length,0);
  await api("/api/onboarding",{});
  const state = await api("/api/state");
  assert.equal(state.onboardingComplete,true);
  const stateFile = join(scratch,"state.json");
  const urlFile = join(scratch,"launcher-url");
  await Promise.all([writeFile(stateFile,JSON.stringify(state)),writeFile(urlFile,url)]);
  browser = launch(edge,[
    "--headless=new","--disable-gpu","--no-first-run","--no-default-browser-check",
    "--disable-background-networking","--disable-extensions","--disable-sync",
    "--remote-debugging-address=127.0.0.1","--remote-debugging-port=0","--user-data-dir="+browserProfile,
    "--proxy-server="+proxy,"--proxy-bypass-list=127.0.0.1","about:blank",
  ],{stdio:"ignore"});
  const port = await until(async () => {
    const [value] = (await readFile(join(browserProfile,"DevToolsActivePort"),"utf8")).split(/\r?\n/);
    if (!/^\d+$/.test(value)) return false;
    const pages = await (await fetch("http://127.0.0.1:"+value+"/json/list",
      {signal:AbortSignal.timeout(800)})).json();
    return pages.some(page => page.type === "page" && page.url === "about:blank") && value;
  },browser,"Microsoft Edge did not start in its temporary profile");
  const reader = join(dirname(fileURLToPath(import.meta.url)),"reader.mjs");
  test = launch(process.execPath,[reader,port,urlFile,stateFile,profile,scratch,output],{stdio:"inherit"});
  await new Promise((resolve,reject) => {
    const timer = setTimeout(() => reject(new Error("Reader smoke timed out")),110_000);
    test.once("error",error => { clearTimeout(timer); reject(error); });
    test.once("exit",(code,signal) => {
      clearTimeout(timer);
      if (code === 0) resolve();
      else reject(new Error("Reader smoke failed: " + (code ?? signal)));
    });
  });
  assert.equal((await api("/api/state")).onboardingComplete,true);
  assert.equal((await api("/api/briefs")).length,5,"The native app must retain the three synthetic archive records and the two saved manual briefs");
  console.log("Native Windows " + arch + ": Edge rendered both saved briefs and opened the offline HTML export.");
} finally {
  const shutdown = await Promise.allSettled([stop(test),stop(browser),stop(app)]);
  await rm(scratch,{recursive:true,force:true,maxRetries:10,retryDelay:150});
  for (const result of shutdown) {
    if (result.status === "rejected") throw result.reason;
  }
}
