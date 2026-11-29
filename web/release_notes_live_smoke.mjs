import assert from "node:assert/strict";
import {execFile, spawn} from "node:child_process";
import {readFile} from "node:fs/promises";
import {join} from "node:path";
import {promisify} from "node:util";

const [edge, profile, scenario] = process.argv.slice(2);
const wait = ms => new Promise(resolve => setTimeout(resolve, ms));
let launch = "";
for await (const chunk of process.stdin) launch += chunk;
assert.ok(/^http:\/\/127\.0\.0\.1:\d+\/#key=[A-Za-z0-9_-]{43}$/.test(launch), "Invalid local launch URL");
assert.ok(scenario === "initial" || scenario === "acknowledged");

const browser = spawn(edge, [
  "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
  "--disable-background-networking", "--remote-debugging-address=127.0.0.1",
  "--remote-debugging-port=0", `--user-data-dir=${profile}`,
  "--proxy-server=http://127.0.0.1:1", "--proxy-bypass-list=127.0.0.1",
  "about:blank",
], {stdio:"ignore", windowsHide:true});
let bootFailed = false;
browser.on("error", () => { bootFailed = true; });
let socket;
let connected = false;
const requests = new Map();

async function browserPage() {
  const deadline = Date.now() + 16000;
  while (Date.now() < deadline && !bootFailed && browser.exitCode === null) {
    try {
      const [port] = (await readFile(join(profile, "DevToolsActivePort"), "utf8")).split(/\r?\n/);
      assert.match(port, /^\d+$/);
      const response = await fetch(`http://127.0.0.1:${port}/json/list`, {signal:AbortSignal.timeout(700)});
      const pages = await response.json();
      const page = pages.find(candidate => candidate.type === "page" && candidate.url === "about:blank")
        ?? pages.find(candidate => candidate.type === "page");
      if (page) {
        const debuggerURL = new URL(page.webSocketDebuggerUrl);
        assert.ok(debuggerURL.origin === `ws://127.0.0.1:${port}` || debuggerURL.origin === `ws://localhost:${port}`);
        return debuggerURL;
      }
    } catch {
      // Edge may create the DevTools port file before its first page is ready.
    }
    await wait(120);
  }
  throw new Error("DevTools was not ready within 16 seconds");
}

try {
  socket = new WebSocket(await browserPage());
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("DevTools handshake timed out")), 3000);
    socket.addEventListener("open", () => {
      clearTimeout(timer);
      resolve();
    }, {once:true});
    socket.addEventListener("error", () => {
      clearTimeout(timer);
      reject(new Error("DevTools handshake failed"));
    }, {once:true});
  });
  connected = true;
  let nextID = 0;
  socket.addEventListener("message", ({data}) => {
    const result = JSON.parse(data);
    const request = requests.get(result.id);
    if (!request) return;
    requests.delete(result.id);
    clearTimeout(request.timer);
    if (result.error) request.reject(new Error("DevTools rejected " + request.method));
    else request.resolve(result.result);
  });
  const command = (method, params = {}) => new Promise((resolve, reject) => {
    const id = ++nextID;
    const timer = setTimeout(() => {
      requests.delete(id);
      reject(new Error("DevTools timed out for " + method));
    }, 4000);
    requests.set(id, {method, timer, resolve, reject});
    socket.send(JSON.stringify({id, method, params}));
  });
  const evaluate = async expression => {
    const result = await command("Runtime.evaluate", {expression, returnByValue:true});
    assert.ok(!result.exceptionDetails, "JavaScript evaluation failed");
    return result.result.value;
  };
  const until = async (expression, description) => {
    const deadline = Date.now() + 8000;
    do {
      if (await evaluate(expression)) return;
      await wait(75);
    } while (Date.now() < deadline);
    throw new Error(description);
  };
  const click = async id => {
    await until(`document.getElementById('${id}')?.getClientRects().length > 0`, id + " was not visible");
    await evaluate(`document.getElementById('${id}').click()`);
  };
  const newsOpen = "document.getElementById('release-news')?.open === true";
  const confirmNews = async () => {
    await until(newsOpen, "Nouveautés did not open");
    assert.match(await evaluate("document.querySelector('#release-news h2').textContent"), /Nouveautés/);
    assert.match(await evaluate("document.getElementById('release-news-version').textContent"), /0\.6\.3/);
    const highlights = await evaluate("document.getElementById('release-news-highlights').textContent");
    assert.match(highlights, /derniers réglages/);
    assert.match(highlights, /Modifier/);
    assert.match(highlights, /premier brief.*exemple/);
    assert.match(highlights, /public analysis de Stoic/);
    assert.match(highlights, /Walter.*@Deitaone/);
  };

  await command("Emulation.setDeviceMetricsOverride", {width:1280, height:820, deviceScaleFactor:1, mobile:false});
  await command("Page.navigate", {url:launch});
  await until("document.getElementById('version')?.textContent.trim() === 'v0.6.3'", "0.6.3 did not finish startup in Edge");
  assert.ok(!(await evaluate("document.getElementById('guide')?.open === true")), "Completed onboarding opened again");
  if (scenario === "initial") {
    await confirmNews();
    assert.equal(await evaluate("document.getElementById('release-news-seen').textContent"), "Compris");
    await click("release-news-seen");
    await until(`!(${newsOpen}) && document.getElementById('release-news-alert').hidden`, "Compris did not dismiss the news");
    console.log("Edge showed Nouveautés automatically for 0.6.3; Compris acknowledged them.");
  } else {
    assert.ok(!(await evaluate(newsOpen)), "Acknowledged release notes opened again after restart");
    assert.ok(await evaluate("document.getElementById('release-news-alert').hidden"), "Acknowledged release banner reappeared");
    await click("updates-button");
    await until("document.getElementById('updates').open", "Mises à jour did not open");
    await click("updates-release-news");
    await confirmNews();
    assert.equal(await evaluate("document.getElementById('release-news-seen').textContent"), "Fermer");
    console.log("Edge kept Nouveautés closed after restart and reopened them from Mises à jour.");
    await click("release-news-seen");
    await until(`!(${newsOpen})`, "Reopened release notes did not close");
    await until("document.getElementById('brief-title')?.textContent === 'Brief de contrôle NQ / ES'", "Saved brief did not reopen");
    await until("document.getElementById('observations')?.getClientRects().length > 0", "L’essentiel did not render");
    assert.equal(await evaluate("document.getElementById('observations-title').textContent"), "L’essentiel");
    assert.match(await evaluate("document.querySelector('[data-instrument=NQ]').textContent"), /Cotation différée/);
    assert.match(await evaluate("document.querySelector('[data-instrument=ES]').textContent"), /Clôture RTH/);
    await click("read-full-brief");
    await until("document.activeElement?.id === 'brief-text'", "Read full brief did not focus the preserved brief");
    assert.match(await evaluate("document.getElementById('brief-text').textContent"), /Exemple avec données fictives/);
    console.log("Edge showed the retained NQ/ES brief and L’essentiel on the profile without saved generation settings.");
    await click("guide-button");
    await until("document.getElementById('guide')?.open === true", "Bien démarrer did not reopen from the library");
    assert.equal(await evaluate("document.getElementById('guide-start').textContent"), "Nouveau brief");
    assert.equal(await evaluate("document.getElementById('guide-sample').textContent"), "Voir un exemple");
    assert.ok(!(await evaluate("document.getElementById('guide-details').open")), "Detailed setup was expanded by default");
    await click("guide-close");
    await click("sources-button");
    await until("document.getElementById('sources')?.open && !document.getElementById('source-grid').hidden", "Sources did not load");
    await click("discord-use-public-analysis");
    assert.equal(await evaluate("document.getElementById('discord-target').value"), "https://discord.com/channels/1104484460981928038/1288147789565661309");
    await click("x-add-deitaone");
    assert.match(await evaluate("document.getElementById('x-target').value"), /^@deitaone$/i);
    console.log("Edge reopened the simplified guide and applied the Stoic and Walter source shortcuts without contacting either provider.");

  }
} catch (error) {
  if (connected) throw error;
  console.error("Headless Edge unavailable: " + error.message);
  process.exitCode = 69;
} finally {
  for (const {timer} of requests.values()) clearTimeout(timer);
  socket?.close();
  if (browser.pid && browser.exitCode === null) {
    const taskkill = join(process.env.SystemRoot, "System32", "taskkill.exe");
    await promisify(execFile)(taskkill, ["/PID", String(browser.pid), "/T", "/F"], {timeout:8000, windowsHide:true}).catch(() => {
      if (browser.exitCode === null) browser.kill();
    });
  }
}
