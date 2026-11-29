import assert from "node:assert/strict";
import {readFile, writeFile} from "node:fs/promises";
import {join} from "node:path";

const [port, launchFile, stateFile, profile, scratch, out] = process.argv.slice(2);
const url = await readFile(launchFile, "utf-8");
const debuggerURL = `http://127.0.0.1:${port}`;
const pages = await (await fetch(`${debuggerURL}/json/list`)).json();
const page = pages.find(item => item.type === "page" && item.url === "about:blank");
assert.ok(page,"Edge must expose its blank test tab");
const socket = new WebSocket(page.webSocketDebuggerUrl);
await new Promise((resolve, reject) => {
  socket.addEventListener("open", resolve, {once:true});
  socket.addEventListener("error", reject, {once:true});
});

const wait = (millis) => new Promise(resolve => setTimeout(resolve, millis));
const listeners = new Map();
let nextId = 0;
let routingFailure;
const exceptions = [];
function cdp(method, params = {}) {
  const id = ++nextId;
  return new Promise((resolve, reject) => {
    listeners.set(id, response => response.error ? reject(new Error(JSON.stringify(response.error))) : resolve(response.result));
    socket.send(JSON.stringify({id, method, params}));
  });
}
async function evaluate(expression) {
  const result = await cdp("Runtime.evaluate", {expression, returnByValue:true, awaitPromise:true});
  if (result.exceptionDetails) {
    throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text);
  }
  return result.result.value;
}
async function until(expression) {
  for (let attempt = 0; attempt < 95; attempt++) {
    if (routingFailure) throw routingFailure;
    if (await evaluate(expression).catch(() => false)) return;
    await wait(90);
  }
  const diagnostic = await evaluate(`Array.from(document.querySelectorAll('dialog[open]')).map(x=>x.id).join(',')`).catch(() => "navigation");
  assert.fail(`Attente Edge: ${expression}\nFenêtres ouvertes: ${diagnostic || "aucune"}\n${exceptions.join("\n")}`);
}
const visible = (id) => `!!document.getElementById(${JSON.stringify(id)})?.getClientRects().length`;
const dialog = (id) => `document.getElementById(${JSON.stringify(id)})?.open === true`;
async function click(id) {
  await until(visible(id) + ` && !document.getElementById(${JSON.stringify(id)}).disabled`);
  await evaluate(`document.getElementById(${JSON.stringify(id)}).click()`);
}
async function value(id, val, event = "input") {
  await evaluate(`(()=>{
    const field = document.getElementById(${JSON.stringify(id)});
    field.value = ${JSON.stringify(val)};
    field.dispatchEvent(new Event(${JSON.stringify(event)}, {bubbles:true}));
  })()`);
}
async function viewport(width, height = 860) {
  const mobile = width <= 430;
  await cdp("Emulation.setDeviceMetricsOverride", {width,height,deviceScaleFactor:1,mobile});
  await cdp("Emulation.setTouchEmulationEnabled", {enabled:mobile});
}
async function screenshot(label) {
  if (!out) return;
  await wait(130);
  const frame = await cdp("Page.captureScreenshot", {format:"png",fromSurface:true});
  await writeFile(join(out, `${label}.png`), Buffer.from(frame.data, "base64"));
}
const state = JSON.parse(await readFile(stateFile, "utf-8"));
const origin = new URL(url).origin;
const by = id => "document.getElementById(" + JSON.stringify(id) + ")";
const query = selector => "document.querySelector(" + JSON.stringify(selector) + ")";
const includes = (id, text) => by(id) + "?.textContent.includes(" + JSON.stringify(text) + ")";
const filled = (id, text) => by(id) + "?.value === " + JSON.stringify(text);
const generation = [];
const prep = [];
let onboardingWrites = 0;
let sourceWrites = 0;
const externalAttempts = [];
let failNext = true;
let marketClosed = false;
let quickGenerationBlock = "";
let lastGeneration;
let hold;
let eachID = 1;
let manualReference;
let manualDraftActive = false;

async function respond(requestId, body, responseCode = 200) {
  await cdp("Fetch.fulfillRequest", {
    requestId, responseCode, responseHeaders:[{name:"Content-Type",value:"application/json; charset=utf-8"}],
    body:Buffer.from(JSON.stringify(body)).toString("base64"),
  });
}

async function saved(requestId, title) {
  const id = String(eachID++).padStart(32, "0");
  const document = {
    schema:"nq-es-brief/v1",title,generatedAt:new Date(Date.now()+eachID).toISOString(),marketClosed,
    text:"## NQ\n\nRepères du test.\n\n## ES\n\nDonnées de vérification.", sources:[],
  };
  await writeFile(join(profile, "briefs", id + ".json"), JSON.stringify(document));
  return respond(requestId, {id, document, lastGeneration}, 201);
}

async function route({requestId, request}) {
  const parsed = new URL(request.url);
  if (parsed.origin !== origin) {
    if (["http:","https:"].includes(parsed.protocol)) externalAttempts.push(parsed.hostname);
    return cdp("Fetch.failRequest", {requestId,errorReason:"BlockedByClient"});
  }
  const key = request.method + " " + parsed.pathname;
  switch (key) {
    case "GET /api/state":
      return respond(requestId, {
        ...state,marketClosed,lastGeneration,manualDraftActive,quickGenerationBlock,
        modelProviders:{...state.modelProviders,claude:{configured:true},gemini:{configured:false}},
      });
    case "GET /api/models":
      assert.equal(parsed.searchParams.get("provider"),"claude");
      return respond(requestId,[
        {id:"test-model-a",displayName:"Modèle de test A"},
        {id:"test-model-b",displayName:"Modèle de test B"},
      ]);
    case "GET /api/update":
      return respond(requestId,{automatic:false,supported:true,status:"current"});
    case "POST /api/onboarding":
      onboardingWrites++;
      state.onboardingComplete = true;
      break;
    case "POST /api/generate": {
      const input = JSON.parse(request.postData || "{}");
      generation.push(input);
      if (hold) await hold;
      if (failNext) {
        failNext = false;
        return respond(requestId,{error:"Les données de test sont momentanément indisponibles."},422);
      }
      if (!marketClosed) lastGeneration = {provider:"claude",model:"test-model-b",gexMode:"public"};
      return saved(requestId,marketClosed ? "Synthèse de contrôle" : input.quick ? "Brief rapide de contrôle" : "Premier brief de contrôle");
    }
    case "POST /api/manual/prepare":
      prep.push(JSON.parse(request.postData || "{}"));
      manualReference = "A".repeat(43);
      manualDraftActive = true;
      return respond(requestId,{reference:manualReference,prompt:"Prompt synthétique pour Claude ou Gemini",expiresAt:new Date(Date.now()+300_000).toISOString()});
    case "POST /api/manual/finish": {
      const input = JSON.parse(request.postData || "{}");
      assert.equal(input.reference,manualReference);
      manualDraftActive = false;
      lastGeneration = {provider:"manual",gexMode:"without"};
      return saved(requestId,"Brief de contrôle en copier-coller");
    }
    case "POST /api/bootstrap":
      break;
    default:
      if (request.method !== "GET") {
        if (key.startsWith("POST /api/sources/")) sourceWrites++;
        throw new Error("Action non prévue : " + key);
      }
  }
  return cdp("Fetch.continueRequest",{requestId});
}

socket.addEventListener("message", ({data}) => {
  const message = JSON.parse(data);
  if (message.method === "Fetch.requestPaused") {
    void route(message.params).catch(async error => {
      routingFailure = error;
      await cdp("Fetch.failRequest",{requestId:message.params.requestId,errorReason:"BlockedByClient"}).catch(() => {});
    });
  }
  if (message.method === "Runtime.exceptionThrown") exceptions.push(message.params.exceptionDetails.exception?.description || message.params.exceptionDetails.text);
  listeners.get(message.id)?.(message);
  listeners.delete(message.id);
});

async function overflow(width) {
  const dims = await evaluate("({scroll:document.documentElement.scrollWidth,width:innerWidth,dialogs:Array.from(document.querySelectorAll('dialog[open]'), elm => [elm.scrollWidth,elm.clientWidth])})");
  assert.equal(dims.width,width);
  assert.ok(dims.scroll <= dims.width+2, width + " px : " + JSON.stringify(dims));
  for (const [scroll,client] of dims.dialogs) assert.ok(scroll <= client+2, JSON.stringify(dims));
}

async function openLibrary() {
  if (!await evaluate(visible("guide-button")) && await evaluate(visible("archive-toggle"))) await click("archive-toggle");
}

try {
  await cdp("Runtime.enable");
  await cdp("Fetch.enable",{patterns:[{urlPattern:"*"}]});
  await cdp("Emulation.setEmulatedMedia",{features:[{name:"prefers-color-scheme",value:"light"}]});
  await viewport(320);
  await cdp("Page.navigate",{url});
  await until(dialog("guide"));
  await until(visible("guide-start") + " && " + visible("guide-sample"));
  await overflow(320);
  await screenshot("01-guide-320");
  assert.equal(generation.length,0);
  await click("guide-sample");
  await until("!" + dialog("guide") + " && " + includes("brief-title","Exemple"));
  assert.equal(onboardingWrites,0);
  await openLibrary();
  await click("guide-button");
  await until(dialog("guide"));
  await click("guide-close");
  await until("!" + dialog("guide"));
  assert.equal(onboardingWrites,0);
  await openLibrary();
  await click("guide-button");
  await click("guide-start");
  await until(dialog("composer") + " && " + visible("generator"));
  if (!await evaluate(filled("provider-picker","claude"))) await value("provider-picker","claude","change");
  await until("!" + by("model-picker") + ".disabled && " + query("#model-picker option[value='test-model-b']") + " !== null");
  await value("model-picker","test-model-b","change");
  if (!await evaluate(by("composer-options")+".open")) await evaluate(query("#composer-options summary")+".click()");
  await value("gex-mode","public","change");
  await value("note","Note utilisée une seule fois");
  await value("source-url","https://example.com/note");
  await click("generate-button");
  await until(includes("composer-status","momentanément indisponibles"));
  assert.equal(onboardingWrites,0);
  assert.equal(generation[0].model,"test-model-b");
  await click("generate-button");
  await until(includes("brief-title","Premier brief de contrôle") + " && !" + dialog("composer"));
  for (let i = 0; i < 20 && !onboardingWrites; i++) await wait(80);
  assert.equal(onboardingWrites,1);
  assert.equal(generation[1].provider,"claude");
  assert.equal(generation[1].model,"test-model-b");
  assert.equal(generation[1].note,"Note utilisée une seule fois");
  console.log("Guide compact à 320 px, exemple et report indépendants, fin mémorisée uniquement après le premier brief réussi.");

  await viewport(390);
  await until(visible("quick-generate") + " && " + visible("quick-modify"));
  await until(includes("quick-settings","Claude"));
  assert.ok(await evaluate(by("new-button") + ".classList.contains('button-secondary')"));
  await overflow(390);
  await screenshot("02-generation-rapide-390");
  await click("quick-modify");
  await until(dialog("composer") + " && " + filled("model-picker","test-model-b") + " && " + filled("gex-mode","public"));
  await click("composer-close");
  assert.equal(generation.length,2);
  let release;
  hold = new Promise(resolve => {release = resolve;});
  await click("quick-generate");
  for (let i=0; i<25 && generation.length===2; i++) await wait(60);
  const count = generation.length;
  assert.equal(count,3);
  await evaluate(by("quick-generate")+".click()");
  await wait(180);
  assert.equal(generation.length,count);
  release();
  hold = undefined;
  await until(includes("brief-title","Brief rapide de contrôle"));
  const quick = generation.at(-1);
  assert.equal(quick.quick,true);
  for (const field of ["note","sourceURL"]) assert.ok(!quick[field]);
  console.log("Modifier retrouve les réglages du brief. Un seul clic envoie une requête rapide, sans réutiliser note ni lien.");

  quickGenerationBlock = "model";
  await cdp("Page.reload");
  await until(includes("quick-settings","indisponible") + " && " + visible("quick-modify"));
  assert.ok(!await evaluate(visible("quick-generate")));
  assert.equal(generation.length,3);
  quickGenerationBlock = "";

  await viewport(320);
  await click("sources-button");
  await until(dialog("sources") + " && " + visible("discord-use-public-analysis") + " && " + visible("x-add-deitaone"));
  await click("discord-use-public-analysis");
  await until(filled("discord-target","https://discord.com/channels/1104484460981928038/1288147789565661309"));
  await value("discord-target","https://discord.com/channels/424242424242424242/313131313131313131");
  await click("discord-use-public-analysis");
  await until("document.activeElement.id === 'discord-keep-target'");
  await click("discord-keep-target");
  await until(filled("discord-target","https://discord.com/channels/424242424242424242/313131313131313131"));
  await click("discord-use-public-analysis");
  await click("discord-replace-target");
  await until(filled("discord-target","https://discord.com/channels/1104484460981928038/1288147789565661309"));
  await click("x-add-deitaone");
  await until(evalExpression("x-target","deitaone"));
  await until("document.activeElement.id === 'x-target'");
  await value("x-target","@WRiter, @DeitAone");
  await click("x-add-deitaone");
  assert.equal(await evaluate(by("x-target")+".value"),"@WRiter, @DeitAone");
  await value("x-target","@a, @b, @c, @d, @e");
  await click("x-add-deitaone");
  assert.equal(await evaluate(by("x-target")+".value"),"@a, @b, @c, @d, @e");
  assert.equal(sourceWrites,0);
  await overflow(320);
  await screenshot("03-sources-320");
  await click("sources-close");
  console.log("Raccourcis Stoic et Walter vérifiés sans enregistrement ni requête externe. Autres cibles et limite de cinq comptes préservées.");

  lastGeneration = {provider:"manual",gexMode:"without"};
  await cdp("Page.reload");
  await until(includes("quick-generate","Préparer le prompt") + " && " + visible("quick-generate"));
  await click("quick-generate");
  await until(dialog("composer") + " && " + visible("manual-result"));
  assert.deepEqual(prep,[{gexMode:"without",quick:true}]);
  await value("manual-reply",'{"extrait":"Réponse de test"}');
  await click("manual-close");
  await until(includes("new-button","Reprendre le brief") + " && !" + visible("quick-generation"));
  await click("new-button");
  await until(filled("manual-reply",'{"extrait":"Réponse de test"}'));
  await click("manual-import");
  await until(includes("brief-title","Brief de contrôle en copier-coller"));
  console.log("Le réglage sans clé prépare un seul prompt et laisse Reprendre le brief prioritaire.");

  marketClosed = true;
  await viewport(1440);
  await cdp("Page.reload");
  await until("!" + dialog("guide") + " && " + visible("quick-generate"));
  await until(includes("quick-generate","synthèse"));
  await click("quick-generate");
  await until(includes("brief-title","Synthèse de contrôle"));
  assert.equal(generation.at(-1).marketRecap,true);
  assert.equal(generation.at(-1).quick,true);
  assert.ok(!generation.at(-1).model);
  assert.equal(onboardingWrites,1);
  assert.equal(externalAttempts.length,0);
  assert.deepEqual(exceptions,[]);
  console.log("Au redémarrage de l’interface, guide terminé et synthèse hors séance disponible en un clic.");
} finally {
  socket.close();
}

function evalExpression(id, text) {
  return by(id) + "?.value.toLowerCase().includes(" + JSON.stringify(text) + ")";
}
